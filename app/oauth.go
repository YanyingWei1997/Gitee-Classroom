package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"
)

type oauthCredentials struct {
	clientID     string
	clientSecret string
}

// desktopLoginMode 由 Windows 交付构建的链接参数设定。
var desktopLoginMode string

func (s *Service) OAuthAvailable() bool {
	return desktopLoginMode != "token-only" && s.oauthConfig.clientID != "" && s.oauthConfig.clientSecret != ""
}

var oauthTokenURL = "https://gitee.com/oauth/token"         // 测试可注入
var oauthAuthorizeURL = "https://gitee.com/oauth/authorize" // 测试可注入
var oauthPort = "7863"                                      // 与码云后台注册的回调地址一致

type oauthFlow struct {
	ln              net.Listener
	srv             *http.Server
	state           string
	timer           *time.Timer
	ctx             context.Context
	cancel          context.CancelFunc
	callbackStarted bool // 由 Service.mu 保护
}

// StartOAuthLogin 起本机回调监听并打开码云授权页，结果经 classroom:login 事件通知。
func (s *Service) StartOAuthLogin() error {
	if !s.OAuthAvailable() {
		return errors.New("网页授权尚未配置，请使用私人令牌连接")
	}
	s.mu.Lock()
	if s.oauth != nil {
		s.mu.Unlock()
		return errors.New("登录已经在进行中")
	}
	if s.busy || s.token != "" {
		s.mu.Unlock()
		return errors.New("当前不能开始网页登录，请等操作结束或先换人")
	}
	ln, err := net.Listen("tcp", "127.0.0.1:"+oauthPort)
	if err != nil {
		s.mu.Unlock()
		return errors.New("登录通道被占用，请改用下面的令牌登录")
	}
	buf := make([]byte, 16)
	if _, err = rand.Read(buf); err != nil {
		s.mu.Unlock()
		ln.Close()
		return errors.New("无法开始登录，请重试")
	}
	ctx, cancel := context.WithCancel(context.Background())
	f := &oauthFlow{ln: ln, state: hex.EncodeToString(buf), ctx: ctx, cancel: cancel}
	redirect := "http://127.0.0.1:" + oauthPort + "/callback"
	mux := http.NewServeMux()
	mux.HandleFunc("/callback", func(w http.ResponseWriter, r *http.Request) { s.oauthCallback(w, r, f, redirect) })
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) { http.Error(w, "not found", 400) })
	f.srv = &http.Server{Handler: mux, ReadHeaderTimeout: 10 * time.Second}
	f.timer = time.AfterFunc(3*time.Minute, func() {
		s.finishOAuth(f, User{}, "", errors.New("登录等待超时，请重新点击「登录码云」"))
	})
	s.oauth = f
	s.mu.Unlock()
	go f.srv.Serve(ln)
	q := url.Values{
		"client_id":     {s.oauthConfig.clientID},
		"redirect_uri":  {redirect},
		"response_type": {"code"},
		"scope":         {"user_info projects"},
		"state":         {f.state},
	}
	if s.open == nil || s.open(oauthAuthorizeURL+"?"+q.Encode()) != nil {
		s.finishOAuth(f, User{}, "", errors.New("无法打开浏览器，请改用下面的令牌登录"))
		return errors.New("无法打开浏览器，请改用下面的令牌登录")
	}
	return nil
}

// CancelOAuthLogin 学生主动取消等待。
func (s *Service) CancelOAuthLogin() error {
	s.mu.Lock()
	f := s.oauth
	s.oauth = nil
	s.mu.Unlock()
	f.stop()
	return nil
}

func (f *oauthFlow) stop() {
	if f == nil {
		return
	}
	f.timer.Stop()
	f.cancel()
	_ = f.ln.Close()
	// 关闭监听，同时让正在返回结果的回调页面完整送达。
	go func() { _ = f.srv.Shutdown(context.Background()) }()
}

func (s *Service) oauthCallback(w http.ResponseWriter, r *http.Request, f *oauthFlow, redirect string) {
	q := r.URL.Query()
	if q.Get("state") != f.state {
		http.Error(w, "state mismatch", 400)
		return
	}
	code, denied := q.Get("code"), q.Get("error") != ""
	if code == "" && !denied {
		http.Error(w, "missing code", http.StatusBadRequest)
		return
	}
	s.mu.Lock()
	active := s.oauth == f && !f.callbackStarted
	if active {
		f.callbackStarted = true
	}
	s.mu.Unlock()
	if !active {
		writeOAuthPage(w, "当前链接已处理", "可以关闭此标签页，回到码云助手查看登录状态。")
		return
	}
	if denied {
		s.finishOAuth(f, User{}, "", errors.New("你取消了授权。可以重新点击「登录码云」，或改用令牌登录"))
		writeOAuthPage(w, "已取消授权", "可以关闭此标签页，回到码云助手重试。")
		return
	}

	// 先确认应用已经登录，再向浏览器显示结果。慢网络需要有明确的等待上限。
	ctx, cancel := context.WithTimeout(f.ctx, 15*time.Second)
	defer cancel()
	u, token, err := s.authorizedUser(ctx, code, redirect)
	switch {
	case !s.finishOAuth(f, u, token, err):
		writeOAuthPage(w, "登录已取消或超时", "可以关闭此标签页，回到码云助手重试。")
	case err != nil:
		writeOAuthPage(w, "登录未完成", "可以关闭此标签页，回到码云助手查看提示并重试。")
	default:
		writeOAuthPage(w, "登录成功", "可以关闭此标签页，回到码云助手继续。")
	}
}

func (s *Service) authorizedUser(ctx context.Context, code, redirect string) (User, string, error) {
	token, err := s.exchangeOAuthCode(ctx, code, redirect)
	if err != nil {
		return User{}, "", err
	}
	var u User
	if err := s.requestContext(ctx, "GET", "/user", token, nil, &u); err != nil {
		return User{}, "", err
	}
	if !validSlug(u.Login) || u.ID < 1 {
		return User{}, "", errors.New("码云未返回可用的账号信息，请重试")
	}
	return u, token, nil
}

func writeOAuthPage(w http.ResponseWriter, title, message string) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Referrer-Policy", "no-referrer")
	fmt.Fprintf(w, `<!doctype html><html lang="zh-CN"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1"><title>%s · 码云助手</title><style>
body{font-family:system-ui,sans-serif;margin:0;padding:clamp(24px,8vw,96px);color:#172334;background:#f5f7f9}main{max-width:36rem}h1{margin:0 0 12px}p{margin:0;line-height:1.6}
@media(prefers-color-scheme:dark){body{color:#e9eff5;background:#151e29}}
</style></head><body><main><h1>%s</h1><p>%s</p></main></body></html>`, html.EscapeString(title), html.EscapeString(title), html.EscapeString(message))
}

func (s *Service) finishOAuth(f *oauthFlow, u User, token string, err error) bool {
	s.mu.Lock()
	if s.oauth != f {
		s.mu.Unlock()
		return false
	}
	var saveErr error
	if token != "" && err == nil {
		st := s.store.Load()
		if !strings.EqualFold(st.User.Login, u.Login) {
			st = sessionState{}
		}
		st.Token, st.User = token, u
		saveErr = s.store.Save(st)
		s.setSessionLocked(u, token, st.Group, false)
	}
	s.oauth = nil
	s.mu.Unlock()
	f.stop()
	if s.update != nil {
		switch {
		case err != nil:
			s.update("classroom:login", "err:"+err.Error())
		case token != "":
			s.update("classroom:login", "ok:"+u.Login)
			if saveErr != nil || s.store.path == "" {
				s.update("classroom:notice", "登录成功，但无法保存会话。重新打开后需再次登录。")
			}
		}
	}
	return true
}

// exchangeOAuthCode 用授权码换访问令牌；错误信息不含令牌与 secret。
func (s *Service) exchangeOAuthCode(ctx context.Context, code, redirect string) (string, error) {
	form := url.Values{
		"grant_type":    {"authorization_code"},
		"client_id":     {s.oauthConfig.clientID},
		"client_secret": {s.oauthConfig.clientSecret},
		"code":          {code},
		"redirect_uri":  {redirect},
	}
	req, err := http.NewRequestWithContext(ctx, "POST", oauthTokenURL, strings.NewReader(form.Encode()))
	if err != nil {
		return "", errors.New("登录请求无效")
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "application/json")
	resp, err := s.http.Do(req)
	if err != nil {
		return "", errNetwork
	}
	defer resp.Body.Close()
	var out struct {
		AccessToken string `json:"access_token"`
		Error       string `json:"error"`
	}
	if json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&out) != nil {
		return "", errors.New("授权没有完成，请重试")
	}
	if out.AccessToken == "" {
		return "", errors.New("授权没有完成，请重试")
	}
	return out.AccessToken, nil
}
