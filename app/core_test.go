package main

import (
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const tokenA = "Test_Fake_Personal_Token_123"

func mock(t *testing.T, h http.HandlerFunc) *Service {
	t.Helper()
	v := httptest.NewServer(h)
	t.Cleanup(v.Close)
	s := newService()
	s.base = v.URL
	s.store = newSessionStore(filepath.Join(t.TempDir(), "session.json"))
	return s
}
func write(t *testing.T, dir, name, data string) {
	t.Helper()
	if e := os.WriteFile(filepath.Join(dir, name), []byte(data), 0600); e != nil {
		t.Fatal(e)
	}
}
func TestAskpassRecognizesOnlyGiteeHTTPS(t *testing.T) {
	prompts := map[string]string{
		"Username for 'https://gitee.com': ":                 "CLASSROOM_USER",
		"Password for 'https://student@gitee.com': ":         "CLASSROOM_PAT",
		"Password for 'https://gitee.com/student/project': ": "CLASSROOM_PAT",
		"Password for 'https://example.org': ":               "",
		"Password for 'http://gitee.com': ":                  "",
	}
	for prompt, want := range prompts {
		if got := askpassKey(prompt); got != want {
			t.Errorf("askpassKey(%q) = %q, want %q", prompt, got, want)
		}
	}
}

func TestSessionAndRepoFilters(t *testing.T) {
	s := mock(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+tokenA {
			w.WriteHeader(401)
			return
		}
		if strings.Contains(r.URL.String(), tokenA) {
			t.Error("token in URL")
		}
		switch r.URL.Path {
		case "/user":
			io.WriteString(w, `{"login":"student1","id":1}`)
		case "/user/repos":
			io.WriteString(w, `[{"full_name":"student1/lab-1","private":true},{"full_name":"student1/lab-2","private":true},{"full_name":"student1/public","private":false},{"full_name":"other/private","private":true},{"full_name":"student1/CON","private":true}]`)
		default:
			t.Error(r.URL.Path)
			w.WriteHeader(404)
		}
	})
	if _, e := s.Login(" \u200b" + tokenA + "  "); e != nil {
		t.Fatal(e)
	}
	if st := s.State(); st.User != "student1" || st.Busy {
		t.Fatal(st)
	}
	rows, e := s.ListRepos()
	if e != nil || len(rows) != 3 || rows[2].Full != "student1/public" {
		t.Fatal(rows, e)
	}
	if _, _, e = s.begin(true); e != nil {
		t.Fatal(e)
	}
	if s.Logout() == nil {
		t.Fatal("cleared active session")
	}
	s.done()
	if e = s.Logout(); e != nil {
		t.Fatal(e)
	}
	if st := s.State(); st.User != "" || s.token != "" {
		t.Fatal(st)
	}
	if _, e = s.ListRepos(); e == nil {
		t.Fatal("access survived logout")
	}
}
func TestPreviewIsReadOnlyAndCommitBeforeRemote(t *testing.T) {
	s := mock(t, func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/user":
			io.WriteString(w, `{"login":"student1","id":1}`)
		case r.Method == "GET":
			w.WriteHeader(404)
		case r.Method == "POST":
			if e := r.ParseForm(); e != nil || r.Form.Get("private") != "true" || r.Form.Get("auto_init") != "false" {
				t.Error("expected private uninitialised repo")
			}
			w.WriteHeader(403)
		}
	})
	if _, e := s.Login(tokenA); e != nil {
		t.Fatal(e)
	}
	dir := filepath.Join(t.TempDir(), "中文 路径")
	if e := os.Mkdir(dir, 0700); e != nil {
		t.Fatal(e)
	}
	write(t, dir, "作业 01.py", "print('lesson')")
	write(t, dir, ".gitignore", "hidden.txt\n")
	write(t, dir, "hidden.txt", tokenA)
	p, e := s.PreviewUpload(dir, "lab-01")
	if e != nil || !p.Create || !equalList(p.Files, []string{".gitignore", "作业 01.py"}) {
		t.Fatal(p, e)
	}
	if _, e = os.Stat(filepath.Join(dir, ".git")); !os.IsNotExist(e) {
		t.Fatal("preview touched project")
	}
	unconfirmed := p
	unconfirmed.Files = nil
	if e = s.UploadConfirmed(dir, "lab-01", "demo", unconfirmed); e == nil {
		t.Fatal("unconfirmed upload proceeded")
	}
	if e = s.UploadConfirmed(dir, "lab-01", "demo", p); e == nil || !strings.Contains(e.Error(), "403") {
		t.Fatal(e)
	}
	b, e := s.git(dir, User{}, "", "log", "-1", "--format=%s")
	if e != nil || strings.TrimSpace(string(b)) != "demo" {
		t.Fatalf("git log: %q %v", b, e)
	}
	if e = s.Status(dir); e != nil {
		t.Fatal(e)
	}
	localGit(t, s, dir, "remote", "add", "origin", "https://gitee.com/student1/lab-01.git")
	if _, e = s.PreviewUpload(dir, "wrong-repo"); e == nil {
		t.Fatal("wrong origin accepted")
	}
	write(t, dir, "bad.txt", tokenA)
	if _, e = s.PreviewUpload(dir, "lab-01"); e == nil {
		t.Fatal("secret accepted")
	}
}
func TestNoGitCredentialPersistence(t *testing.T) {
	t.Setenv("GIT_CONFIG_COUNT", "1")
	t.Setenv("GIT_CONFIG_KEY_0", "credential.helper")
	t.Setenv("GIT_CONFIG_VALUE_0", "store")
	env := strings.Join(gitEnv(User{Login: "user"}, tokenA), "\n")
	if strings.Contains(env, "GIT_CONFIG_KEY_0") || !strings.Contains(env, "GIT_CONFIG_GLOBAL="+os.DevNull) {
		t.Fatal("inherited Git config not isolated")
	}
	if strings.Contains(strings.Join(gitEnv(User{}, ""), "\n"), tokenA) {
		t.Fatal("token copied to ordinary local commands")
	}
}

func localGit(t *testing.T, s *Service, dir string, args ...string) string {
	t.Helper()
	b, err := s.git(dir, User{}, "", args...)
	if err != nil {
		t.Fatal(args, err)
	}
	return strings.TrimSpace(string(b))
}

func TestFolderInfoAutoPairing(t *testing.T) {
	s := newService()
	s.user, s.token = User{Login: "student1"}, tokenA
	dir := filepath.Join(t.TempDir(), "中文 作业目录")
	if e := os.Mkdir(dir, 0700); e != nil {
		t.Fatal(e)
	}
	info, e := s.FolderInfo(dir)
	if e != nil || info.Kind != "new" || info.Repo != "" {
		t.Fatal(info, e)
	}
	localGit(t, s, dir, "init", "-b", "main")
	localGit(t, s, dir, "remote", "add", "origin", "https://gitee.com/student1/lab-01.git")
	info, e = s.FolderInfo(dir)
	if e != nil || info.Kind != "paired" || info.Repo != "lab-01" || info.Branch != "main" || !strings.HasSuffix(info.Path, "中文 作业目录") {
		t.Fatal(info, e)
	}
	localGit(t, s, dir, "config", "--local", "--add", "remote.origin.url", "https://gitee.com/student1/lab-02")
	info, e = s.FolderInfo(dir)
	if e != nil || info.Kind != "unlinked" {
		t.Fatal(info, e)
	}
	if _, e = s.Pull(dir); e == nil || !strings.Contains(e.Error(), "未连接") {
		t.Fatal(e)
	}
}

func TestDownloadConflictAndMissingPerRepo(t *testing.T) {
	s := mock(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/repos/student1/lab-01" {
			io.WriteString(w, `{"full_name":"student1/lab-01","private":true}`)
			return
		}
		w.WriteHeader(404)
	})
	s.user, s.token = User{Login: "student1"}, tokenA
	dir := t.TempDir()
	write(t, dir, "lab-01", "keep")
	got, e := s.Download(dir, []string{"lab-01", "lab-02"})
	if e != nil || len(got) != 2 || got[0].Path != "" || got[1].Path != "" ||
		!strings.Contains(got[0].Reason, "同名") || !strings.Contains(got[1].Reason, "未找到") {
		t.Fatal(got, e)
	}
	b, e := os.ReadFile(filepath.Join(dir, "lab-01"))
	if e != nil || string(b) != "keep" {
		t.Fatal(string(b), e)
	}
}

func TestApplyFetchedDistinguishesFourStates(t *testing.T) {
	s := newService()
	dir := t.TempDir()
	g := func(args ...string) string { return localGit(t, s, dir, args...) }
	commit := func(msg string) string {
		g("add", "lesson.txt")
		g("-c", "user.name=Student", "-c", "user.email=student@example.invalid", "commit", "-m", msg)
		return g("rev-parse", "HEAD")
	}
	target := func(sha string) {
		write(t, filepath.Join(dir, ".git"), "FETCH_HEAD", sha+"\t\tbranch 'main' of mock\n")
	}
	g("init", "-b", "main")
	write(t, dir, "lesson.txt", "base")
	base := commit("base")
	target(base)
	if m, e := s.applyFetched(dir, User{}); e != nil || !strings.Contains(m, "已经是最新版") {
		t.Fatal(m, e)
	}
	write(t, dir, "lesson.txt", "local")
	local := commit("local")
	target(base)
	if _, e := s.applyFetched(dir, User{}); e == nil || !strings.Contains(e.Error(), "尚未上传") {
		t.Fatal(e)
	}
	g("checkout", "--detach", base)
	write(t, dir, "lesson.txt", "remote")
	remote := commit("remote")
	g("checkout", "main")
	target(remote)
	if _, e := s.applyFetched(dir, User{}); e == nil || !strings.Contains(e.Error(), "各有新的提交") {
		t.Fatal(e)
	}
	if g("rev-parse", "HEAD") != local {
		t.Fatal("divergence changed current branch")
	}
	g("branch", "from-base", base)
	g("checkout", "from-base")
	target(remote)
	if m, e := s.applyFetched(dir, User{}); e != nil || m != "本地项目已更新。" {
		t.Fatal(m, e)
	}
	if g("rev-parse", "HEAD") != remote {
		t.Fatal("did not update by fast-forward")
	}
}

func TestSaveLocalAndHistoryDoNotTouchRemote(t *testing.T) {
	s := mock(t, func(w http.ResponseWriter, r *http.Request) {
		t.Error("local save or history contacted server")
		w.WriteHeader(500)
	})
	s.user, s.token = User{Login: "student1", ID: 1}, tokenA
	p := filepath.Join(t.TempDir(), "课堂 作业")
	if err := os.Mkdir(p, 0700); err != nil {
		t.Fatal(err)
	}
	write(t, p, "练习 01.py", "print('hello')")
	files, err := s.PreviewSave(p)
	if err != nil || len(files) != 1 || files[0] != "练习 01.py" {
		t.Fatal(files, err)
	}
	if _, err = os.Stat(filepath.Join(p, ".git")); !os.IsNotExist(err) {
		t.Fatal("preview created repo")
	}
	if err = s.SaveLocal(p, "完成练习", nil); err == nil {
		t.Fatal("accepted empty confirmation")
	}
	if err = s.SaveLocal(p, "完成练习", files); err != nil {
		t.Fatal(err)
	}
	f, err := s.FolderInfo(p)
	if err != nil || f.Kind != "local" || f.Repo != "" || f.Branch != "main" {
		t.Fatal(f, err)
	}
	h, err := s.History(p)
	if err != nil || !strings.Contains(h, "完成练习") {
		t.Fatal(h, err)
	}
	files, err = s.PreviewSave(p)
	if err != nil || len(files) != 0 {
		t.Fatal(files, err)
	}
}

func TestGitLogMarksActualCommandResults(t *testing.T) {
	s := newService()
	u := User{Login: "student1", ID: 1}
	p := t.TempDir()
	var events []string
	s.update = func(event, line string) { events = append(events, event+"|"+line) }

	if err := s.initLocal(p, u, "main"); err != nil {
		t.Fatal(err)
	}
	write(t, p, "练习.txt", "第一次提交")
	if err := s.commitFiles(p, u, []string{"练习.txt"}, "完成练习"); err != nil {
		t.Fatal(err)
	}
	err := s.commitFiles(p, u, []string{"不存在.txt"}, "无法提交")
	if err == nil || !strings.Contains(err.Error(), "Git add 未完成") || !strings.Contains(err.Error(), "pathspec") {
		t.Fatalf("git add should report its real command and error: %v", err)
	}
	if _, err := s.gitLogged(p, u, "", "git clone｜下载仓库", "clone", "--", filepath.Join(p, "missing"), "copy"); err == nil {
		t.Fatal("git clone accepted a missing repository")
	}
	wantProgress := "classroom:log|正在执行：git clone｜下载仓库\nclassroom:git-failure|git clone｜下载仓库"
	if got := strings.Join(events[len(events)-2:], "\n"); got != wantProgress {
		t.Fatalf("clone did not log a start before failure:\n%s", got)
	}
	s.user, s.token = u, tokenA
	if err := s.Status(p); err != nil {
		t.Fatal(err)
	}
	if got := events[len(events)-1]; got != "classroom:git-success|git status｜查看当前分支与文件改动\n## main" {
		t.Fatalf("git status did not keep its output with the result: %q", got)
	}
	status := make([]string, 0, len(events))
	for _, event := range events {
		// 只记录可见命令的结果；内部检查和普通说明不带结果状态。
		if strings.HasPrefix(event, "classroom:git-") {
			command, _, _ := strings.Cut(event, "｜")
			status = append(status, command)
		}
	}
	want := "classroom:git-success|git init\nclassroom:git-success|git add\nclassroom:git-success|git commit\nclassroom:git-failure|git add\nclassroom:git-failure|git clone\nclassroom:git-success|git status"
	if got := strings.Join(status, "\n"); got != want {
		t.Fatalf("wrong Git result log:\n%s\nwant:\n%s", got, want)
	}
}

func TestDownloadPlanAndPairedFolderConflict(t *testing.T) {
	s := mock(t, func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, `{"full_name":"student1/lab-01","private":true}`)
	})
	s.user, s.token = User{Login: "student1", ID: 1}, tokenA
	parent := filepath.Join(t.TempDir(), "取回 作业")
	if e := os.Mkdir(parent, 0700); e != nil {
		t.Fatal(e)
	}
	parent, e := canonical(parent)
	if e != nil {
		t.Fatal(e)
	}
	rows, e := s.PlanDownload(parent, []string{"lab-01"})
	if e != nil || len(rows) != 1 || rows[0].Destination != filepath.Join(parent, "lab-01") {
		t.Fatal(rows, e)
	}
	p := rows[0].Destination
	if _, e = os.Stat(p); !os.IsNotExist(e) {
		t.Fatal("preview created folder")
	}
	if _, e = s.PlanDownload(parent, []string{"../bad"}); e == nil {
		t.Fatal("accepted invalid slug")
	}
	if e = os.Mkdir(p, 0700); e != nil {
		t.Fatal(e)
	}
	localGit(t, s, p, "init", "-b", "main")
	localGit(t, s, p, "remote", "add", "origin", "https://gitee.com/student1/lab-01.git")
	write(t, p, "keep", "local")
	rows, e = s.Download(parent, []string{"lab-01"})
	if e != nil || len(rows) != 1 || !rows[0].CanUpdate || rows[0].Path != "" || rows[0].Destination != p {
		t.Fatal(rows, e)
	}
	b, e := os.ReadFile(filepath.Join(p, "keep"))
	if e != nil || string(b) != "local" {
		t.Fatal(string(b), e)
	}
}
