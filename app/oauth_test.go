package main

import (
	"context"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

// oauthStub 提供假的令牌端点，记录是否被调用。
func oauthStub(t *testing.T, reply string) (*httptest.Server, *int) {
	t.Helper()
	calls := 0
	v := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		_ = r.ParseForm()
		if r.Form.Get("grant_type") != "authorization_code" || r.Form.Get("code") == "" || r.Form.Get("client_secret") == "" {
			t.Error("换码请求参数不完整")
		}
		io.WriteString(w, reply)
	}))
	t.Cleanup(v.Close)
	return v, &calls
}

func configureTestOAuth(t *testing.T) {
	t.Helper()
	t.Setenv("GITEE_OAUTH_CLIENT_ID", "fixture-client")
	t.Setenv("GITEE_OAUTH_CLIENT_SECRET", "fixture-secret")
}

func useStub(t *testing.T, v *httptest.Server) {
	t.Helper()
	configureTestOAuth(t)
	old := oauthTokenURL
	oauthTokenURL = v.URL
	t.Cleanup(func() { oauthTokenURL = old })
}

func TestOAuthExchangeCode(t *testing.T) {
	v, _ := oauthStub(t, `{"access_token":"tok-xyz","expires_in":86400}`)
	useStub(t, v)
	s := newService()
	tok, err := s.exchangeOAuthCode(context.Background(), "abc", "http://127.0.0.1:7863/callback")
	if err != nil || tok != "tok-xyz" {
		t.Fatal(tok, err)
	}
}

func TestOAuthExchangeDenied(t *testing.T) {
	v, _ := oauthStub(t, `{"error":"invalid_grant"}`)
	useStub(t, v)
	s := newService()
	if _, err := s.exchangeOAuthCode(context.Background(), "bad", "http://127.0.0.1:7863/callback"); err == nil || !strings.Contains(err.Error(), "授权没有完成") {
		t.Fatal(err)
	}
}

// startFlow 起真实登录流程（随机端口），返回回调地址和 state。
func startFlow(t *testing.T, s *Service) (string, string) {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := strings.TrimPrefix(ln.Addr().String(), "127.0.0.1:")
	ln.Close()
	old := oauthPort
	oauthPort = port
	t.Cleanup(func() { oauthPort = old })
	var opened string
	s.open = func(u string) error { opened = u; return nil }
	if err := s.StartOAuthLogin(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.CancelOAuthLogin() })
	if !strings.Contains(opened, "gitee.com/oauth/authorize") || !strings.Contains(opened, "client_id=") {
		t.Fatal("授权页地址不对", opened)
	}
	return "http://127.0.0.1:" + port, s.oauth.state
}

func TestOAuthCallbackFlow(t *testing.T) {
	v, calls := oauthStub(t, `{"access_token":"tok-xyz"}`)
	useStub(t, v)
	s := mock(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/user" && r.Header.Get("Authorization") == "Bearer tok-xyz" {
			io.WriteString(w, `{"login":"student1","id":1}`)
			return
		}
		w.WriteHeader(404)
	})
	s.store = newSessionStore(filepath.Join(t.TempDir(), "session.json"))
	var mu sync.Mutex
	var events []string
	s.update = func(ev, line string) { mu.Lock(); events = append(events, ev+"|"+line); mu.Unlock() }
	cb, state := startFlow(t, s)

	// 错误路径 → 400
	checkOAuthPage(t, cb+"/other", http.StatusBadRequest, "not found")

	// 浏览器看到成功页时，软件已登录并发出成功事件。
	checkOAuthPage(t, cb+"/callback?code=abc&state="+url.QueryEscape(state), http.StatusOK, "登录成功", "可以关闭此标签页，回到码云助手继续。")
	mu.Lock()
	defer mu.Unlock()
	ok := false
	for _, e := range events {
		if strings.HasPrefix(e, "classroom:login|ok:student1") {
			ok = true
		}
	}
	if !ok {
		t.Fatal(events)
	}
	if *calls != 1 {
		t.Fatal("换码次数", *calls)
	}
	if s.token != "tok-xyz" || s.user.Login != "student1" {
		t.Fatal("登录态未写入")
	}
	if got := s.store.Load(); got.Token != "tok-xyz" {
		t.Fatal("状态文件未写入")
	}
}

func TestOAuthStateMismatch(t *testing.T) {
	v, calls := oauthStub(t, `{"access_token":"tok-xyz"}`)
	useStub(t, v)
	s := mock(t, func(w http.ResponseWriter, r *http.Request) { t.Error("不应换码或请求用户") })
	cb, _ := startFlow(t, s)
	checkOAuthPage(t, cb+"/callback?code=abc&state=wrong-state", http.StatusBadRequest, "state mismatch")
	if *calls != 0 {
		t.Fatal("state 不匹配时不得换码")
	}
}

func TestOAuthNotConfigured(t *testing.T) {
	t.Setenv("GITEE_OAUTH_CLIENT_ID", "fixture-client")
	t.Setenv("GITEE_OAUTH_CLIENT_SECRET", "")
	s := newService()
	s.open = func(string) error { t.Fatal("未配置密钥时不应打开浏览器"); return nil }
	if s.OAuthAvailable() || s.StartOAuthLogin() == nil || s.oauth != nil {
		t.Fatal("未配置密钥时不应发起 OAuth 流程")
	}
}

func TestTokenOnlyBuildIgnoresOAuthConfiguration(t *testing.T) {
	configureTestOAuth(t)
	original := desktopLoginMode
	desktopLoginMode = "token-only"
	t.Cleanup(func() { desktopLoginMode = original })
	s := newService()
	s.open = func(string) error { t.Fatal("令牌版不应发起浏览器授权"); return nil }
	if s.OAuthAvailable() || s.StartOAuthLogin() == nil || s.oauth != nil {
		t.Fatal("令牌版不得开放浏览器授权")
	}
}

func TestOAuthPortBusy(t *testing.T) {
	configureTestOAuth(t)
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	old := oauthPort
	oauthPort = strings.TrimPrefix(ln.Addr().String(), "127.0.0.1:")
	t.Cleanup(func() { oauthPort = old })
	s := newService()
	err = s.StartOAuthLogin()
	if err == nil || !strings.Contains(err.Error(), "被占用") {
		t.Fatal(err)
	}
}

func TestOAuthDeniedCallback(t *testing.T) {
	v, calls := oauthStub(t, `{"access_token":"tok-xyz"}`)
	useStub(t, v)
	s := mock(t, func(w http.ResponseWriter, r *http.Request) { t.Error("拒绝授权不应换码") })
	var mu sync.Mutex
	var events []string
	s.update = func(ev, line string) { mu.Lock(); events = append(events, ev+"|"+line); mu.Unlock() }
	cb, state := startFlow(t, s)
	checkOAuthPage(t, cb+"/callback?error=access_denied&state="+url.QueryEscape(state), http.StatusOK, "已取消授权", "可以关闭此标签页")
	mu.Lock()
	defer mu.Unlock()
	found := false
	for _, e := range events {
		if strings.HasPrefix(e, "classroom:login|err:") && strings.Contains(e, "取消") {
			found = true
		}
	}
	if !found || *calls != 0 {
		t.Fatal("拒绝授权应发取消事件且不换码", events, *calls)
	}
}

func checkOAuthPage(t *testing.T, address string, status int, expected ...string) {
	t.Helper()
	client := http.Client{Timeout: 20 * time.Second}
	resp, err := client.Get(address)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil || resp.StatusCode != status {
		t.Fatalf("OAuth page: HTTP %d, %v", resp.StatusCode, err)
	}
	for _, text := range expected {
		if !strings.Contains(string(body), text) {
			t.Errorf("OAuth page missing %q", text)
		}
	}
	if status == http.StatusOK && resp.Header.Get("Cache-Control") != "no-store" {
		t.Error("OAuth result page must not be cached")
	}
}

func TestOAuthFailedCallbackShowsRetry(t *testing.T) {
	v, _ := oauthStub(t, `{"error":"invalid_grant"}`)
	useStub(t, v)
	s := mock(t, func(http.ResponseWriter, *http.Request) { t.Error("failed exchange must not request the account") })
	cb, state := startFlow(t, s)
	checkOAuthPage(t, cb+"/callback?code=bad&state="+url.QueryEscape(state), http.StatusOK, "登录未完成", "回到码云助手查看提示并重试")
	if s.State().User != "" || s.store.Load().Token != "" {
		t.Fatal("failed exchange must not log in")
	}
}

func TestOAuthCancelWhileVerifying(t *testing.T) {
	v, _ := oauthStub(t, `{"access_token":"tok-xyz"}`)
	useStub(t, v)
	started := make(chan struct{})
	unblock := make(chan struct{})
	s := mock(t, func(w http.ResponseWriter, r *http.Request) {
		close(started)
		select {
		case <-unblock:
			io.WriteString(w, `{"login":"student1","id":1}`)
		case <-r.Context().Done():
		}
	})
	defer close(unblock)
	cb, state := startFlow(t, s)
	client := http.Client{Timeout: 5 * time.Second}
	type result struct {
		body []byte
		err  error
	}
	response := make(chan result, 1)
	go func() {
		res, err := client.Get(cb + "/callback?code=abc&state=" + url.QueryEscape(state))
		if err != nil {
			response <- result{err: err}
			return
		}
		defer res.Body.Close()
		body, err := io.ReadAll(res.Body)
		response <- result{body, err}
	}()
	select {
	case <-started:
	case <-time.After(3 * time.Second):
		t.Fatal("account verification did not start")
	}
	select {
	case <-response:
		t.Fatal("browser received a result before account verification")
	default:
	}
	if err := s.CancelOAuthLogin(); err != nil {
		t.Fatal(err)
	}
	select {
	case r := <-response:
		if r.err != nil || !strings.Contains(string(r.body), "登录已取消或超时") {
			t.Fatalf("unexpected canceled OAuth page: %s, %v", r.body, r.err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("cancel did not finish the browser response")
	}
	if s.State().User != "" || s.store.Load().Token != "" {
		t.Fatal("canceled verification must not log in")
	}
}
