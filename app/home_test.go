package main

import (
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"
)

// fakeRemote 把 remoteURL 指向本地目录，用裸仓库模拟码云远端。
func fakeRemote(t *testing.T) string {
	t.Helper()
	base := t.TempDir()
	old := remoteBase
	remoteBase = base
	t.Cleanup(func() { remoteBase = old })
	return base
}

// bareRepo 在假远端建一个带一次提交的裸仓库。
func bareRepo(t *testing.T, s *Service, base, owner, name string) string {
	t.Helper()
	path := filepath.Join(base, owner, name+".git")
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	seed := t.TempDir()
	g := func(dir string, args ...string) {
		if _, err := s.git(dir, User{}, "", args...); err != nil {
			t.Fatal(args, err)
		}
	}
	g(seed, "init", "-b", "main")
	write(t, seed, "README.md", "seed")
	g(seed, "add", "README.md")
	g(seed, "-c", "user.name=Seed", "-c", "user.email=seed@example.invalid", "commit", "-m", "seed")
	g(seed, "init", "--bare", "-b", "main", path)
	g(seed, "push", path, "HEAD:refs/heads/main")
	return path
}

func pairStore(s *Service, repos ...PairedRepo) {
	_ = s.store.Save(sessionState{Token: s.token, User: s.user, Group: s.group, Repos: repos})
}

// emptyBare 建一个没有提交的空裸仓库（首次上传的目标）。
func emptyBare(t *testing.T, s *Service, base, owner, name string) {
	t.Helper()
	path := filepath.Join(base, owner, name+".git")
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	if _, err := s.git(t.TempDir(), User{}, "", "init", "--bare", "-b", "main", path); err != nil {
		t.Fatal(err)
	}
}

func TestUploadRegistersPairing(t *testing.T) {
	base := fakeRemote(t)
	s := mock(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/user":
			io.WriteString(w, `{"login":"student1","id":1}`)
		case "/repos/student1/lab-01":
			io.WriteString(w, `{"full_name":"student1/lab-01","private":true,"default_branch":"main"}`)
		default:
			w.WriteHeader(404)
		}
	})
	emptyBare(t, s, base, "student1", "lab-01")
	s.user, s.token = User{Login: "student1", ID: 1}, tokenA
	dir := filepath.Join(t.TempDir(), "lab-01")
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	write(t, dir, "作业.txt", "done")
	p, err := s.PreviewUpload(dir, "lab-01")
	if err != nil {
		t.Fatal(err)
	}
	if err = s.UploadConfirmed(dir, "lab-01", "首次上传", p); err != nil {
		t.Fatal(err)
	}
	st := s.store.Load()
	if len(st.Repos) != 1 || st.Repos[0].Name != "lab-01" || st.Repos[0].Kind != "personal" || st.Repos[0].LastUpload == "" {
		t.Fatal(st.Repos)
	}
}

func TestDownloadRegistersPairing(t *testing.T) {
	base := fakeRemote(t)
	s := mock(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/repos/student1/lab-01":
			io.WriteString(w, `{"full_name":"student1/lab-01","private":true,"default_branch":"main"}`)
		case "/repos/lead/teamwork":
			io.WriteString(w, `{"full_name":"lead/teamwork","private":true,"default_branch":"main"}`)
		default:
			w.WriteHeader(404)
		}
	})
	s.user, s.token = User{Login: "student1", ID: 1}, tokenA
	bareRepo(t, s, base, "student1", "lab-01")
	bareRepo(t, s, base, "lead", "teamwork")
	parent := t.TempDir()
	rows, err := s.Download(parent, []string{"lab-01"})
	if err != nil || rows[0].Path == "" {
		t.Fatal(rows, err)
	}
	s.group = GroupInfo{Full: "lead/teamwork", URL: "https://gitee.com/lead/teamwork"}
	row, err := s.GroupDownload(t.TempDir())
	if err != nil || row.Path == "" {
		t.Fatal(row, err)
	}
	st := s.store.Load()
	kinds := map[string]string{}
	for _, r := range st.Repos {
		kinds[r.Name] = r.Kind
	}
	if kinds["lab-01"] != "personal" || kinds["teamwork"] != "group" {
		t.Fatal(st.Repos)
	}
}

func TestHomeStatusMissingAndDirty(t *testing.T) {
	s := newService()
	s.user, s.token = User{Login: "student1"}, tokenA
	s.store = newSessionStore(filepath.Join(t.TempDir(), "session.json"))
	dir := filepath.Join(t.TempDir(), "lab-01")
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	localGit(t, s, dir, "init", "-b", "main")
	write(t, dir, "a.txt", "1")
	localGit(t, s, dir, "add", "a.txt")
	localGit(t, s, dir, "-c", "user.name=S", "-c", "user.email=s@i", "commit", "-m", "c")
	pairStore(s,
		PairedRepo{Name: "lab-01", Kind: "personal", Path: dir},
		PairedRepo{Name: "gone", Kind: "personal", Path: filepath.Join(t.TempDir(), "gone")},
	)
	v := s.HomeStatus()
	if len(v.Cards) != 2 {
		t.Fatal(v)
	}
	if v.Cards[0].Local != "clean" {
		t.Fatal(v.Cards[0])
	}
	if v.Cards[1].Local != "missing" {
		t.Fatal(v.Cards[1])
	}
	write(t, dir, "a.txt", "changed")
	v = s.HomeStatus()
	if v.Cards[0].Local != "dirty" {
		t.Fatal(v.Cards[0])
	}
}

func TestCheckRemote(t *testing.T) {
	base := fakeRemote(t)
	s := newService()
	s.user, s.token = User{Login: "student1"}, tokenA
	s.store = newSessionStore(filepath.Join(t.TempDir(), "session.json"))
	bare := bareRepo(t, s, base, "student1", "lab-01")
	parent := t.TempDir()
	dir := filepath.Join(parent, "lab-01")
	if _, err := s.git(parent, s.user, s.token, "clone", "--no-recurse-submodules", "--", bare, dir); err != nil {
		t.Fatal(err)
	}
	pairStore(s, PairedRepo{Name: "lab-01", Kind: "personal", Path: dir})
	got := s.CheckRemote()
	if got["personal/lab-01"] != "uptodate" {
		t.Fatal(got)
	}
	write(t, dir, "local-only.txt", "local commit")
	localGit(t, s, dir, "add", "local-only.txt")
	localGit(t, s, dir, "-c", "user.name=Test", "-c", "user.email=test@example.invalid", "commit", "-m", "local")
	if got := s.CheckRemote(); got["personal/lab-01"] != "ahead" {
		t.Errorf("saved-only commit must not be marked synced: %v", got)
	}
	if got := s.HomeStatus().Cards[0].Local; got != "clean" {
		t.Fatalf("saved changes should still leave a clean worktree: %s", got)
	}
	// 远端多一个提交
	other := t.TempDir()
	if _, err := s.git(other, s.user, s.token, "clone", "--", bare, "w"); err != nil {
		t.Fatal(err)
	}
	w := filepath.Join(other, "w")
	write(t, w, "new.txt", "remote change")
	localGit(t, s, w, "add", "new.txt")
	localGit(t, s, w, "-c", "user.name=S", "-c", "user.email=s@i", "commit", "-m", "remote")
	localGit(t, s, w, "push", "origin", "HEAD:refs/heads/main")
	if _, _, err := s.begin(true); err != nil {
		t.Fatal(err)
	}
	defer s.done()
	fetchHead := filepath.Join(dir, ".git", "FETCH_HEAD")
	if err := os.WriteFile(fetchHead, []byte("foreground fetch marker"), 0600); err != nil {
		t.Fatal(err)
	}
	original := localGit(t, s, dir, "show-ref")
	got = s.CheckRemote()
	if got["personal/lab-01"] != "diverged" || !s.State().Busy {
		t.Fatalf("background remote check must find divergence without taking the foreground lock: %v", got)
	}
	if data, err := os.ReadFile(fetchHead); err != nil || string(data) != "foreground fetch marker" {
		t.Fatalf("background check changed FETCH_HEAD: %q %v", data, err)
	}
	if refs := localGit(t, s, dir, "show-ref"); refs != original {
		t.Fatalf("background check changed refs: %s", refs)
	}
	if err := os.Rename(bare, bare+".offline"); err != nil {
		t.Fatal(err)
	}
	if got := s.CheckRemote(); got["personal/lab-01"] != "unknown" {
		t.Fatalf("unreachable remote must not be marked synced or diverged: %v", got)
	}
}

func TestCheckRemoteDistinguishesSameNameCards(t *testing.T) {
	base := fakeRemote(t)
	s := newService()
	s.user, s.token = User{Login: "member"}, tokenA
	s.store = newSessionStore(filepath.Join(t.TempDir(), "session.json"))
	const name = "team-data"
	bare := bareRepo(t, s, base, "member", name)
	personal, group := t.TempDir(), t.TempDir()
	localGit(t, s, personal, "clone", bare, ".")
	localGit(t, s, group, "clone", bareRepo(t, s, base, "lead", name), ".")
	pairStore(s, PairedRepo{Name: name, Kind: "personal", Path: personal}, PairedRepo{Name: name, Kind: "group", Path: group})
	localGit(t, s, personal, "-c", "user.name=Test", "-c", "user.email=test@example.invalid", "commit", "--allow-empty", "-m", "advance")
	localGit(t, s, personal, "push", "origin", "HEAD:refs/heads/main")
	localGit(t, s, personal, "reset", "--hard", "HEAD~1")
	if got := s.CheckRemote(); got["personal/"+name] != "behind" || got["group/"+name] != "uptodate" {
		t.Fatalf("same-name cards should have independent remote state: %v", got)
	}
}

func TestCheckRemoteUsesSharedDefaultBranch(t *testing.T) {
	base := fakeRemote(t)
	s := newService()
	s.user, s.token = User{Login: "member", ID: 2}, tokenA
	s.store = newSessionStore(filepath.Join(t.TempDir(), "session.json"))
	bare := bareRepo(t, s, base, "lead", "team")
	dir := t.TempDir()
	localGit(t, s, dir, "clone", bare, ".")
	pairStore(s, PairedRepo{Name: "team", Kind: "group", Path: dir})
	localGit(t, s, dir, "checkout", "-b", "draft")
	localGit(t, s, dir, append(identArgs(s.user), "commit", "--allow-empty", "-m", "draft")...)
	localGit(t, s, dir, "push", "origin", "HEAD:refs/heads/draft")
	if got := s.CheckRemote(); got["group/team"] != "ahead" {
		t.Fatalf("a draft branch has not reached the shared default branch: %v", got)
	}
	localGit(t, s, dir, "push", "origin", "HEAD:refs/heads/main")
	s.offline = true
	if got := s.CheckRemote(); got["group/team"] != "uptodate" || s.HomeStatus().Offline {
		t.Fatalf("check should recover when the remote is reachable again: %v", got)
	}
}

func TestCheckRemoteCancelsStaleCheck(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("测试用 POSIX shell 模拟阻塞的 Git 检查")
	}
	for _, mode := range []string{"logout", "refresh"} {
		t.Run(mode, func(t *testing.T) {
			base := fakeRemote(t)
			s := newService()
			s.user, s.token, s.offline = User{Login: "lead", ID: 1}, tokenA, true
			s.store = newSessionStore(filepath.Join(t.TempDir(), "session.json"))
			root := t.TempDir()
			var repos []PairedRepo
			for _, name := range []string{"first", "second"} {
				dir := filepath.Join(root, name)
				localGit(t, s, root, "clone", bareRepo(t, s, base, "lead", name), dir)
				repos = append(repos, PairedRepo{Name: name, Kind: "personal", Path: dir})
			}
			pairStore(s, repos...)
			realGit, err := executable()
			if err != nil {
				t.Fatal(err)
			}
			trace := filepath.Join(root, "checks")
			t.Setenv("TEST_SYNC_GIT", realGit)
			t.Setenv("TEST_SYNC_TRACE", trace)
			wrapper := filepath.Join(root, "git-wrapper")
			if err := os.WriteFile(wrapper, []byte(`#!/bin/sh
for arg in "$@"; do
    if [ "$arg" = ls-remote ]; then
        first=no
        if [ ! -f "$TEST_SYNC_TRACE" ]; then first=yes; fi
        printf '%s\n' "${PWD##*/}" >> "$TEST_SYNC_TRACE"
        if [ "$first" = yes ]; then exec /bin/sleep 30; fi
        break
    fi
done
exec "$TEST_SYNC_GIT" "$@"
`), 0700); err != nil {
				t.Fatal(err)
			}
			originalGit := preferredGit
			preferredGit = wrapper
			done := make(chan struct{})
			var stale map[string]string
			go func() {
				stale = s.CheckRemote()
				close(done)
			}()
			t.Cleanup(func() {
				s.mu.Lock()
				if s.cancelSync != nil {
					s.cancelSync()
				}
				s.mu.Unlock()
				<-done
				preferredGit = originalGit
			})
			for deadline := time.Now().Add(5 * time.Second); ; {
				if data, _ := os.ReadFile(trace); len(data) > 0 {
					break
				}
				if time.Now().After(deadline) {
					t.Fatal("first Git check did not start")
				}
				time.Sleep(10 * time.Millisecond)
			}
			wantTrace := "first\n"
			if mode == "logout" {
				if err := s.Logout(); err != nil {
					t.Fatal(err)
				}
			} else {
				if got := s.CheckRemote(); got["personal/first"] != "uptodate" || got["personal/second"] != "uptodate" {
					t.Fatalf("latest check must complete independently: %v", got)
				}
				wantTrace += "first\nsecond\n"
			}
			select {
			case <-done:
				if len(stale) != 0 {
					t.Fatalf("canceled check returned stale results: %v", stale)
				}
			case <-time.After(5 * time.Second):
				t.Fatal("stale Git check did not cancel")
			}
			got, err := os.ReadFile(trace)
			if err != nil || string(got) != wantTrace {
				t.Fatalf("canceled check must not contact another repository: %q, %v", got, err)
			}
		})
	}
}

func TestForgetRepo(t *testing.T) {
	s := newService()
	s.user, s.token = User{Login: "student1"}, tokenA
	s.store = newSessionStore(filepath.Join(t.TempDir(), "session.json"))
	dir := t.TempDir()
	pairStore(s,
		PairedRepo{Name: "lab-01", Kind: "personal", Path: dir},
		PairedRepo{Name: "lab-01", Kind: "group", Path: t.TempDir()},
	)
	if err := s.ForgetRepo("lab-01", "personal"); err != nil {
		t.Fatal(err)
	}
	if v := s.HomeStatus(); len(v.Cards) != 1 || v.Cards[0].Kind != "group" {
		t.Fatal(v)
	}
	if _, err := os.Stat(dir); err != nil {
		t.Fatal("ForgetRepo 不应删除文件夹", err)
	}
	if err := s.ForgetRepo("不存在", "personal"); err != nil {
		t.Fatal("移除不存在的仓库应幂等", err)
	}
}

func TestPairingSameNamePersonalAndGroup(t *testing.T) {
	s := newService()
	s.user, s.token = User{Login: "student1", ID: 1}, tokenA
	s.store = newSessionStore(filepath.Join(t.TempDir(), "session.json"))
	s.registerPairing("/A/homework", "homework", "personal", false)
	s.registerPairing("/B/homework", "homework", "group", false)
	st := s.store.Load()
	if len(st.Repos) != 2 {
		t.Fatal("个人与小组同名仓库应并存两张卡", st.Repos)
	}
	if st.Repos[0].Path != "/A/homework" || st.Repos[1].Path != "/B/homework" {
		t.Fatal(st.Repos)
	}
}
