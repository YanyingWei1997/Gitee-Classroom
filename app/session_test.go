package main

import (
	"context"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"testing"
)

func TestStoreRoundTrip(t *testing.T) {
	st := newSessionStore(filepath.Join(t.TempDir(), "session.json"))
	want := sessionState{
		Token: "tok-abc",
		User:  User{Login: "zhangsan", ID: 42},
		Group: GroupInfo{Full: "leader/team-repo", URL: "https://gitee.com/leader/team-repo", Owner: false},
		Repos: []PairedRepo{
			{Name: "homework", Kind: "personal", Path: "/tmp/homework", LastUpload: "2026-12-01T10:00:00Z"},
			{Name: "team-repo", Kind: "group", Path: "/tmp/team-repo", LastUpload: ""},
		},
	}
	if err := st.Save(want); err != nil {
		t.Fatalf("Save: %v", err)
	}
	got := st.Load()
	if got.Token != want.Token || got.User != want.User || got.Group != want.Group {
		t.Fatalf("Load 还原不一致: %+v", got)
	}
	if len(got.Repos) != 2 || got.Repos[0] != want.Repos[0] || got.Repos[1] != want.Repos[1] {
		t.Fatalf("Repos 还原不一致: %+v", got.Repos)
	}
}

func TestStoreMissingFile(t *testing.T) {
	st := newSessionStore(filepath.Join(t.TempDir(), "nope", "session.json"))
	got := st.Load()
	if got.Token != "" || got.User.Login != "" || len(got.Repos) != 0 {
		t.Fatalf("缺失文件应返回零值，得到 %+v", got)
	}
}

func TestStoreCorruptFile(t *testing.T) {
	p := filepath.Join(t.TempDir(), "session.json")
	if err := os.WriteFile(p, []byte(`{"token":"x","repos":[{"name`), 0600); err != nil {
		t.Fatal(err)
	}
	got := newSessionStore(p).Load()
	if got.Token != "" || len(got.Repos) != 0 {
		t.Fatalf("损坏文件应返回零值，得到 %+v", got)
	}
}

func TestStorePermissions(t *testing.T) {
	p := filepath.Join(t.TempDir(), "sub", "session.json")
	st := newSessionStore(p)
	if err := st.Save(sessionState{Token: "t"}); err != nil {
		t.Fatalf("Save: %v", err)
	}
	fi, err := os.Stat(p)
	if err != nil {
		t.Fatal(err)
	}
	if fi.Mode().Perm() != 0600 {
		t.Fatalf("权限应为 0600，得到 %o", fi.Mode().Perm())
	}
}

func TestSessionWithoutUserConfigDirectory(t *testing.T) {
	st := newSessionStore("")
	state := sessionState{Token: tokenA, Repos: []PairedRepo{{Name: "lab", Kind: "personal"}}}
	if err := st.Save(state); err != nil {
		t.Fatal(err)
	}
	if got := st.Load(); got.Token != tokenA || len(got.Repos) != 1 || got.Repos[0].Name != "lab" {
		t.Fatal("应在内存中保留本次会话")
	}
	if err := st.Clear(); err != nil || st.Load().Token != "" {
		t.Fatal("换人后应清除内存会话", err)
	}
}

func TestStoreClear(t *testing.T) {
	p := filepath.Join(t.TempDir(), "session.json")
	st := newSessionStore(p)
	if err := st.Save(sessionState{Token: "t"}); err != nil {
		t.Fatalf("Save: %v", err)
	}
	if err := st.Clear(); err != nil {
		t.Fatalf("Clear: %v", err)
	}
	if _, err := os.Stat(p); !os.IsNotExist(err) {
		t.Fatalf("Clear 后文件应不存在")
	}
	if err := st.Clear(); err != nil {
		t.Fatalf("对不存在文件 Clear 应无错误: %v", err)
	}
}

func tempStore(t *testing.T) *sessionStore {
	t.Helper()
	return newSessionStore(filepath.Join(t.TempDir(), "session.json"))
}

func seedSession(t *testing.T, st *sessionStore) {
	t.Helper()
	err := st.Save(sessionState{
		Token: tokenA,
		User:  User{Login: "student1", ID: 1},
		Group: GroupInfo{Full: "leader/team", URL: "https://gitee.com/leader/team"},
		Repos: []PairedRepo{{Name: "lab-1", Kind: "personal", Path: "/tmp/lab-1"}},
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestResumeNoState(t *testing.T) {
	s := mock(t, func(w http.ResponseWriter, r *http.Request) { t.Error("不应发起网络请求") })
	s.store = tempStore(t)
	v := s.Resume()
	if v.Mode != "wizard" || v.Offline || v.User != "" {
		t.Fatal(v)
	}
}

func TestResumeValidToken(t *testing.T) {
	s := mock(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/user" && r.Header.Get("Authorization") == "Bearer "+tokenA {
			io.WriteString(w, `{"login":"student1","id":1}`)
			return
		}
		w.WriteHeader(404)
	})
	s.store = tempStore(t)
	seedSession(t, s.store)
	v := s.Resume()
	if v.Mode != "home" || v.Offline || v.User != "student1" {
		t.Fatal(v)
	}
	if len(v.Repos) != 1 || v.Repos[0].Name != "lab-1" {
		t.Fatal(v.Repos)
	}
	if s.token != tokenA || s.group.Full != "leader/team" {
		t.Fatal("会话未重建", s.token != tokenA, s.group)
	}
}

func TestResumeExpiredToken(t *testing.T) {
	s := mock(t, func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(401) })
	s.store = tempStore(t)
	seedSession(t, s.store)
	v := s.Resume()
	if v.Mode != "wizard" || v.Reason == "" || v.Offline {
		t.Fatal(v)
	}
	if got := s.store.Load(); got.Token != "" {
		t.Fatal("失效令牌的状态文件应被清除")
	}
}

func TestResumeBusy(t *testing.T) {
	s := mock(t, func(w http.ResponseWriter, r *http.Request) { t.Error("busy 时不应发起请求") })
	s.store = tempStore(t)
	seedSession(t, s.store)
	s.busy = true
	v := s.Resume()
	if v.Mode != "wizard" || v.Reason == "" {
		t.Fatal(v)
	}
	if got := s.store.Load(); got.Token == "" {
		t.Fatal("busy 时不得清除状态文件")
	}
}

func TestResumeOffline(t *testing.T) {
	s := newService()
	s.base = "http://127.0.0.1:1" // 立即拒绝连接
	s.store = tempStore(t)
	seedSession(t, s.store)
	v := s.Resume()
	if v.Mode != "home" || !v.Offline || v.User != "student1" {
		t.Fatal(v)
	}
	if got := s.store.Load(); got.Token == "" {
		t.Fatal("断网不得清除状态文件")
	}
	if s.token != tokenA || s.group.Full != "leader/team" {
		t.Fatal("离线恢复也应重建会话")
	}
}

func TestExitRequiresApprovalWhileIdleAndKeepsState(t *testing.T) {
	s := newService()
	s.store = tempStore(t)
	seedSession(t, s.store)
	if s.canExit() {
		t.Fatal("未经托盘确认不能退出")
	}
	if _, _, err := s.begin(false); err != nil {
		t.Fatal(err)
	}
	if err := s.approveExit(); err == nil || s.canExit() {
		t.Fatal("运行中的操作应阻止退出", err)
	}
	s.done()
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	s.token, s.cancelSync = tokenA, cancel
	if err := s.approveExit(); err != nil || !s.canExit() {
		t.Fatal("空闲时确认后应允许退出", err)
	}
	if _, _, err := s.begin(false); err == nil {
		t.Fatal("确认退出后不能启动新的操作")
	}
	if ctx.Err() == nil || len(s.CheckRemote()) != 0 {
		t.Fatal("退出应停止已有的后台同步检查，并拒绝新的检查")
	}
	if got := s.store.Load(); got.Token == "" || len(got.Repos) != 1 {
		t.Fatal("退出应保留登录和项目记录")
	}
}

func TestReloginPreservesPairings(t *testing.T) {
	s := mock(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/user" {
			io.WriteString(w, `{"login":"student1","id":1}`)
			return
		}
		w.WriteHeader(404)
	})
	s.store = tempStore(t)
	seedSession(t, s.store)
	if _, err := s.Login(tokenA); err != nil {
		t.Fatal(err)
	}
	st := s.store.Load()
	if len(st.Repos) != 1 || st.Repos[0].Name != "lab-1" || st.Group.Full != "leader/team" {
		t.Fatal("同账号重登不应丢失配对与小组", st)
	}
}

func TestLoginDifferentAccountResetsPairings(t *testing.T) {
	s := mock(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/user" {
			io.WriteString(w, `{"login":"student2","id":2}`)
			return
		}
		w.WriteHeader(404)
	})
	s.store = tempStore(t)
	seedSession(t, s.store)
	if _, err := s.Login(tokenA); err != nil {
		t.Fatal(err)
	}
	st := s.store.Load()
	if len(st.Repos) != 0 || st.Group.Full != "" || st.User.Login != "student2" {
		t.Fatal("换账号登录不应继承旧配对", st)
	}
}
