package main

import (
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// diverged 造出"本地和远端各有新提交"的场景，返回学生本机的作业目录。
// sameLine 为 true 时两边改同一文件的同一行（必然冲突）。
func diverged(t *testing.T, sameLine bool) (*Service, string) {
	t.Helper()
	base := fakeRemote(t)
	s := mock(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/repos/student1/lab-01" {
			io.WriteString(w, `{"full_name":"student1/lab-01","private":true,"default_branch":"main"}`)
			return
		}
		w.WriteHeader(404)
	})
	s.user, s.token = User{Login: "student1", ID: 1}, tokenA
	bare := bareRepo(t, s, base, "student1", "lab-01")
	parent := t.TempDir()
	dir := filepath.Join(parent, "lab-01")
	if _, err := s.git(parent, s.user, s.token, "clone", "--", bare, dir); err != nil {
		t.Fatal(err)
	}
	commit := func(d, file, content, msg string) {
		write(t, d, file, content)
		localGit(t, s, d, "add", file)
		localGit(t, s, d, "-c", "user.name=S", "-c", "user.email=s@i", "commit", "-m", msg)
	}
	// 远端（另一位组员）的提交
	other := t.TempDir()
	if _, err := s.git(other, s.user, s.token, "clone", "--", bare, "w"); err != nil {
		t.Fatal(err)
	}
	w := filepath.Join(other, "w")
	if sameLine {
		commit(w, "README.md", "remote version\n", "remote change")
	} else {
		commit(w, "b.txt", "from teammate\n", "remote change")
	}
	localGit(t, s, w, "push", "origin", "HEAD:refs/heads/main")
	// 本地（学生自己）的提交
	if sameLine {
		commit(dir, "README.md", "local version\n", "local change")
	} else {
		commit(dir, "a.txt", "from me\n", "local change")
	}
	return s, dir
}

func TestPullV2AutoMergeDifferentFiles(t *testing.T) {
	s, dir := diverged(t, false)
	r := s.PullV2(dir)
	if r.State != "merged" {
		t.Fatal(r)
	}
	for _, f := range []string{"a.txt", "b.txt"} {
		if _, err := os.Stat(filepath.Join(dir, f)); err != nil {
			t.Fatal("合并后缺少文件", f, err)
		}
	}
	if b := localGit(t, s, dir, "status", "--porcelain"); b != "" {
		t.Fatal("合并后工作区应干净", b)
	}
}

func TestPullV2ConflictSameLines(t *testing.T) {
	s, dir := diverged(t, true)
	r := s.PullV2(dir)
	if r.State != "conflict" || len(r.Conflicts) != 1 || r.Conflicts[0] != "README.md" {
		t.Fatal(r)
	}
}

func conflicted(t *testing.T) (*Service, string) {
	t.Helper()
	s, dir := diverged(t, true)
	if r := s.PullV2(dir); r.State != "conflict" {
		t.Fatal(r)
	}
	return s, dir
}

func TestResolveMineThenFinish(t *testing.T) {
	s, dir := conflicted(t)
	if err := s.ResolveConflict(dir, "README.md", "mine"); err != nil {
		t.Fatal(err)
	}
	if err := s.FinishMerge(dir); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(filepath.Join(dir, "README.md"))
	if string(b) != "local version\n" {
		t.Fatal(string(b))
	}
	if st := localGit(t, s, dir, "status", "--porcelain"); st != "" {
		t.Fatal("完成后工作区应干净", st)
	}
}

func TestResolveTheirs(t *testing.T) {
	s, dir := conflicted(t)
	if err := s.ResolveConflict(dir, "README.md", "theirs"); err != nil {
		t.Fatal(err)
	}
	if err := s.FinishMerge(dir); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(filepath.Join(dir, "README.md"))
	if string(b) != "remote version\n" {
		t.Fatal(string(b))
	}
}

func TestResolveBoth(t *testing.T) {
	s, dir := conflicted(t)
	if err := s.ResolveConflict(dir, "README.md", "both"); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(filepath.Join(dir, "README.md"))
	text := string(b)
	if !strings.Contains(text, "local version") || !strings.Contains(text, "remote version") {
		t.Fatal("两个都要应保留双侧内容", text)
	}
	for _, line := range strings.Split(text, "\n") {
		if strings.HasPrefix(line, "<<<<<<<") || strings.HasPrefix(line, "=======") || strings.HasPrefix(line, ">>>>>>>") {
			t.Fatal("不应残留冲突标记", line)
		}
	}
	if err := s.FinishMerge(dir); err != nil {
		t.Fatal(err)
	}
}

func TestKeepBothRejectsFilesWithoutTextConflict(t *testing.T) {
	for _, content := range []string{
		"one side only\n",
		"binary\x00content\n",
		"<<<<<<< HEAD\nA heading\n=======\nlocal edit\n=======\nremote edit\n>>>>>>> FETCH_HEAD\n",
		"<<<<<<< HEAD\nlocal edit\n=======\nremote edit\n>>>>>>> example\n>>>>>>> FETCH_HEAD\n",
	} {
		dir := t.TempDir()
		const file = "conflict.dat"
		write(t, dir, file, content)
		path := filepath.Join(dir, file)
		if err := keepBothSides(path); err == nil {
			t.Errorf("accepted a file with no mergeable text conflict: %q", content)
		}
		if got, err := os.ReadFile(path); err != nil || string(got) != content {
			t.Fatalf("file was altered after invalid choice: %q, %v", got, err)
		}
	}
}

func TestResolveModifyDeleteConflict(t *testing.T) {
	for _, test := range []struct {
		name, choice  string
		remoteDeleted bool
		wantDeleted   bool
	}{
		{name: "keep local deletion", choice: "mine", wantDeleted: true},
		{name: "keep remote deletion", choice: "theirs", remoteDeleted: true, wantDeleted: true},
		{name: "keep surviving content", choice: "both"},
	} {
		t.Run(test.name, func(t *testing.T) {
			s, dir := diverged(t, true)
			const file = "README.md"
			removeFrom := dir
			if test.remoteDeleted {
				removeFrom = filepath.Join(t.TempDir(), "teammate")
				localGit(t, s, dir, "clone", remoteURL(s.user, "lab-01"), removeFrom)
			}
			localGit(t, s, removeFrom, "rm", "--", file)
			localGit(t, s, removeFrom, "-c", "user.name=Test", "-c", "user.email=test@example.invalid", "commit", "-m", "remove draft")
			if test.remoteDeleted {
				localGit(t, s, removeFrom, "push", "origin", "HEAD:refs/heads/main")
			}
			if r := s.PullV2(dir); r.State != "conflict" || len(r.Conflicts) != 1 || r.Conflicts[0] != file {
				t.Fatalf("expected modify/delete conflict: %+v", r)
			}
			if err := s.ResolveConflict(dir, file, test.choice); err != nil {
				t.Fatal(err)
			}
			if err := s.FinishMerge(dir); err != nil {
				t.Fatal(err)
			}
			got, err := os.ReadFile(filepath.Join(dir, file))
			if test.wantDeleted {
				if !os.IsNotExist(err) {
					t.Fatalf("selected deletion should remove the file: %q, %v", got, err)
				}
			} else if err != nil || string(got) != "remote version\n" {
				t.Fatalf("expected the surviving version: %q, %v", got, err)
			}
			if got := localGit(t, s, dir, "status", "--porcelain"); got != "" {
				t.Fatalf("finished merge left uncommitted changes: %q", got)
			}
		})
	}
}

func TestFinishMergeWithUnresolved(t *testing.T) {
	s, dir := conflicted(t)
	before := localGit(t, s, dir, "rev-parse", "HEAD")
	if err := s.FinishMerge(dir); err == nil {
		t.Fatal("有未解决文件时不应完成合并")
	}
	if got := localGit(t, s, dir, "rev-parse", "HEAD"); got != before {
		t.Fatal("未解决时不应产生新提交")
	}
}

func TestResolveRejectsInvalidChoiceAndFile(t *testing.T) {
	s, dir := conflicted(t)
	if err := s.ResolveConflict(dir, "README.md", "everything"); err == nil {
		t.Fatal("非法选项应被拒绝")
	}
	if err := s.ResolveConflict(dir, "../../etc/passwd", "mine"); err == nil {
		t.Fatal("非冲突文件应被拒绝")
	}
}

func TestPullV2DirtyTreeBlocked(t *testing.T) {
	s, dir := diverged(t, false)
	write(t, dir, "a.txt", "未提交的改动\n")
	before := localGit(t, s, dir, "rev-parse", "HEAD")
	r := s.PullV2(dir)
	if r.State != "blocked" {
		t.Fatal(r)
	}
	if got := localGit(t, s, dir, "rev-parse", "HEAD"); got != before {
		t.Fatal("被拦截时不应发生合并")
	}
}

func TestMergeCommitUsesAppIdentity(t *testing.T) {
	s, dir := diverged(t, false)
	if r := s.PullV2(dir); r.State != "merged" {
		t.Fatal(r)
	}
	if got := localGit(t, s, dir, "log", "-1", "--format=%ae"); got != "gitee-1@users.noreply.invalid" {
		t.Fatal("合并提交必须使用应用注入的身份，得到", got)
	}
}

func TestFinishMergeUsesAppIdentity(t *testing.T) {
	s, dir := conflicted(t)
	if err := s.ResolveConflict(dir, "README.md", "mine"); err != nil {
		t.Fatal(err)
	}
	if err := s.FinishMerge(dir); err != nil {
		t.Fatal(err)
	}
	if got := localGit(t, s, dir, "log", "-1", "--format=%ae"); got != "gitee-1@users.noreply.invalid" {
		t.Fatal("合并提交必须使用应用注入的身份，得到", got)
	}
}

func TestMergeRequiresCheckedRepo(t *testing.T) {
	s, dir := conflicted(t)
	localGit(t, s, dir, "config", "--local", "core.abbrev", "12")
	const expected = "该仓库有自定义 Git 配置"
	if result := s.PullV2(dir); result.State != "blocked" || !strings.Contains(result.Message, expected) {
		t.Fatal(result)
	}
	if err := s.ResolveConflict(dir, "README.md", "mine"); err == nil || !strings.Contains(err.Error(), expected) {
		t.Fatal(err)
	}
	if err := s.FinishMerge(dir); err == nil || !strings.Contains(err.Error(), expected) {
		t.Fatal(err)
	}
}

func TestPullV2ResumesMidMerge(t *testing.T) {
	s, dir := conflicted(t)
	r := s.PullV2(dir) // 学生取消后按提示再点一次
	if r.State != "conflict" || len(r.Conflicts) != 1 || r.Conflicts[0] != "README.md" {
		t.Fatal("合并中间态应恢复冲突处理而不是被拦截", r)
	}
}
