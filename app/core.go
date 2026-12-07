package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"
)

type User struct {
	Login string `json:"login"`
	ID    int64  `json:"id"`
}
type Repo struct {
	Name    string `json:"name"`
	Full    string `json:"full_name"`
	Private *bool  `json:"private"`
	Branch  string `json:"default_branch"`
	Empty   bool   `json:"empty"`
}
type Preview struct {
	Files      []string `json:"files"`
	Create     bool     `json:"create"`
	Target     string   `json:"target"`
	Branch     string   `json:"branch"`
	Visibility string   `json:"visibility"`
}
type FolderInfo struct {
	Path   string `json:"path"`
	Kind   string `json:"kind"`
	Repo   string `json:"repo"`
	Remote string `json:"remote"`
	Branch string `json:"branch"`
}
type DownloadResult struct {
	Repo        string `json:"repo"`
	Path        string `json:"path"`
	Reason      string `json:"reason"`
	Destination string `json:"destination"`
	CanUpdate   bool   `json:"can_update"`
}
type SessionView struct {
	User  string    `json:"user"`
	Busy  bool      `json:"busy"`
	Group GroupInfo `json:"group"`
}

// ResumeView 告诉前端启动后该进引导页还是首页。
type ResumeView struct {
	Mode    string       `json:"mode"` // "wizard" | "home"
	Offline bool         `json:"offline"`
	Reason  string       `json:"reason"`
	User    string       `json:"user"`
	Group   GroupInfo    `json:"group"`
	Repos   []PairedRepo `json:"repos"`
}
type Service struct {
	mu            sync.Mutex
	busy          bool
	exitApproved  bool
	offline       bool
	user          User
	token         string
	group         GroupInfo
	reportPreview *cachedGroupReport
	cancelSync    context.CancelFunc
	store         *sessionStore
	oauth         *oauthFlow
	oauthConfig   oauthCredentials
	open          func(string) error
	copy          func(string) bool
	pick          func(string) (string, error)
	save          func(string) (string, error)
	update        func(string, string)
	base          string
	http          *http.Client
}

var slugRE = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9_.-]{0,79}$`)
var reserved = regexp.MustCompile(`(?i)^(CON|PRN|AUX|NUL|COM[0-9]|LPT[0-9])(?:\.|$)`)
var secrets = regexp.MustCompile(`(?i)(^|/)(\.env(?:$|\.)|\.git-credentials$|id_(rsa|dsa|ecdsa|ed25519)(?:$|\.)|credentials(?:$|\.)|secrets?(?:$|\.))|\.(pem|key|p12|pfx)$`)
var missing = errors.New("仓库未找到")
var errAuth = errors.New("令牌无效或已过期")
var errNetwork = errors.New("连不上码云，请检查机房网络后重试")

func newService() *Service {
	return &Service{
		base:  "https://gitee.com/api/v5",
		store: newSessionStore(defaultStorePath()),
		http:  &http.Client{Timeout: 25 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }},
		oauthConfig: oauthCredentials{
			clientID:     strings.TrimSpace(os.Getenv("GITEE_OAUTH_CLIENT_ID")),
			clientSecret: strings.TrimSpace(os.Getenv("GITEE_OAUTH_CLIENT_SECRET")),
		},
	}
}
func validSlug(s string) bool {
	return slugRE.MatchString(s) && !reserved.MatchString(s) && !strings.HasSuffix(s, ".") && !strings.HasSuffix(strings.ToLower(s), ".git")
}
func (r Repo) owned(u User) bool {
	owner, _, ok := repoParts(r.Full)
	return ok && strings.EqualFold(owner, u.Login)
}

func (r Repo) visibility() string {
	if r.Private == nil {
		return ""
	}
	if *r.Private {
		return "private"
	}
	return "public"
}

func visibilityLabel(visibility string) string {
	if visibility == "public" {
		return "公有"
	}
	return "私有"
}

func validateVisibility(visibility string) error {
	if visibility != "private" && visibility != "public" {
		return errors.New("请选择公有或私有仓库")
	}
	return nil
}
func (s *Service) begin(auth bool) (User, string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.busy {
		return User{}, "", errors.New("上一项操作尚未结束")
	}
	if auth && s.token == "" {
		return User{}, "", errors.New("请先连接码云")
	}
	s.busy = true
	return s.user, s.token, nil
}
func (s *Service) done() { s.mu.Lock(); s.busy = false; s.mu.Unlock() }
func (s *Service) State() SessionView {
	s.mu.Lock()
	defer s.mu.Unlock()
	return SessionView{s.user.Login, s.busy, s.group}
}
func (s *Service) canIdle() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.busy {
		return errors.New("请等当前操作结束，再换人或退出")
	}
	return nil
}
func (s *Service) Logout() error {
	s.mu.Lock()
	if s.busy {
		s.mu.Unlock()
		return errors.New("请等当前操作结束，再换人或退出")
	}
	if err := s.store.Clear(); err != nil {
		s.mu.Unlock()
		return errors.New("无法清除本机登录，请检查用户目录权限后重试")
	}
	f := s.oauth
	s.oauth = nil
	s.setSessionLocked(User{}, "", GroupInfo{}, false)
	s.mu.Unlock()
	f.stop()
	return nil
}

// setSessionLocked 清理上一会话的后台检查和贡献预览。调用时必须持有 s.mu。
func (s *Service) setSessionLocked(u User, token string, group GroupInfo, offline bool) {
	if s.cancelSync != nil {
		s.cancelSync()
		s.cancelSync = nil
	}
	s.user, s.token, s.group, s.offline = u, token, group, offline
	s.reportPreview = nil
}

// Resume 启动时恢复上次会话：仅 401 视为令牌失效，断网降级进首页。
func (s *Service) Resume() ResumeView {
	if _, _, err := s.begin(false); err != nil {
		return ResumeView{Mode: "wizard", Reason: "上一项操作尚未结束，请稍候"}
	}
	defer s.done()
	s.mu.Lock()
	s.setSessionLocked(User{}, "", GroupInfo{}, false)
	s.mu.Unlock()
	st := s.store.Load()
	if st.Token == "" || st.User.Login == "" {
		return ResumeView{Mode: "wizard"}
	}
	var u User
	err := s.request("GET", "/user", st.Token, nil, &u)
	offline := errors.Is(err, errNetwork)
	switch {
	case offline:
		u = st.User
	case err == nil && validSlug(u.Login) && u.ID >= 1:
		// 正常恢复使用码云确认的账号。
	case errors.Is(err, errAuth):
		_ = s.store.Clear()
		return ResumeView{Mode: "wizard", Reason: "上次的登录已失效，请重新连接码云"}
	default:
		return ResumeView{Mode: "wizard", Reason: "码云暂时没有响应，请重新连接"}
	}
	s.mu.Lock()
	s.setSessionLocked(u, st.Token, st.Group, offline)
	s.mu.Unlock()
	return ResumeView{Mode: "home", Offline: offline, User: u.Login, Group: st.Group, Repos: st.Repos}
}

// approveExit 仅在托盘确认后调用，并保留操作锁直到应用退出。
func (s *Service) approveExit() error {
	s.mu.Lock()
	if s.busy {
		s.mu.Unlock()
		return errors.New("请等当前操作结束，再退出")
	}
	s.busy = true
	s.exitApproved = true
	if s.cancelSync != nil {
		s.cancelSync()
		s.cancelSync = nil
	}
	flow := s.oauth
	s.oauth = nil
	s.mu.Unlock()
	flow.stop()
	return nil
}

func (s *Service) canExit() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.exitApproved
}
func (s *Service) ChooseFolder() (string, error) { return s.choose("选择项目文件夹") }
func (s *Service) ChooseSaveFolder() (string, error) {
	p, e := s.choose("选择保存位置，仓库将下载到这个目录下")
	if e != nil || p == "" {
		return p, e
	}
	return canonical(p)
}
func (s *Service) choose(title string) (string, error) {
	if s.pick == nil {
		return "", nil
	}
	_, _, err := s.begin(false)
	if err != nil {
		return "", err
	}
	defer s.done()
	return s.pick(title)
}
func (s *Service) log(line string) {
	if s.update != nil {
		s.update("classroom:log", line)
	}
}
func (s *Service) request(method, path, token string, form url.Values, out any) error {
	return s.requestContext(context.Background(), method, path, token, form, out)
}

func (s *Service) requestContext(ctx context.Context, method, path, token string, form url.Values, out any) error {
	var b io.Reader
	if form != nil {
		b = strings.NewReader(form.Encode())
	}
	req, e := http.NewRequestWithContext(ctx, method, s.base+path, b)
	if e != nil {
		return errors.New("码云请求无效")
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Accept", "application/json")
	if form != nil {
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	resp, e := s.http.Do(req)
	if e != nil {
		return errNetwork
	}
	defer resp.Body.Close()
	switch resp.StatusCode {
	case 404:
		return missing
	case 401:
		return fmt.Errorf("%w，请重新连接码云", errAuth)
	case 403:
		return fmt.Errorf("码云拒绝了请求（%d），请检查令牌或仓库权限", resp.StatusCode)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("码云操作未完成（HTTP %d）", resp.StatusCode)
	}
	if out == nil {
		return nil
	}
	if e = json.NewDecoder(io.LimitReader(resp.Body, 8<<20)).Decode(out); e != nil {
		return errors.New("无法读取码云返回的数据")
	}
	return nil
}
func (s *Service) Login(token string) (User, error) {
	_, _, e := s.begin(false)
	if e != nil {
		return User{}, e
	}
	defer s.done()
	_ = s.CancelOAuthLogin()
	trim := func(r rune) bool {
		return unicode.IsSpace(r) || r == '\u200b' || r == '\ufeff' || r == '\u200e' || r == '\u200f'
	}
	token = strings.TrimFunc(token, trim)
	if len(token) < 8 || len(token) > 1024 || strings.ContainsFunc(token, func(r rune) bool { return r < 33 || r > 126 }) {
		return User{}, errors.New("请粘贴完整私人令牌，不要包含空格")
	}
	var u User
	if e = s.request("GET", "/user", token, nil, &u); e != nil {
		return User{}, e
	}
	if !validSlug(u.Login) || u.ID < 1 {
		return User{}, errors.New("码云未返回可用的账号信息")
	}
	s.mu.Lock()
	// 同账号重登保留已取回的仓库和小组配对；换账号则重新开始。
	st := s.store.Load()
	if !strings.EqualFold(st.User.Login, u.Login) {
		st = sessionState{}
	}
	st.Token, st.User = token, u
	saveErr := s.store.Save(st)
	s.setSessionLocked(u, token, st.Group, false)
	s.mu.Unlock()
	if saveErr != nil || s.store.path == "" {
		s.log("无法保留本机登录，重新打开后需要再次登录。")
	}
	s.log("已连接码云。共用电脑离开前请点「换人」。")
	return u, nil
}
func (s *Service) ListRepos() ([]Repo, error) {
	u, k, e := s.begin(true)
	if e != nil {
		return nil, e
	}
	defer s.done()
	list := []Repo{}
	seen := map[string]bool{}
	for page := 1; page <= 100; page++ {
		var batch []Repo
		if e = s.request("GET", "/user/repos?type=owner&per_page=100&page="+strconv.Itoa(page), k, nil, &batch); e != nil {
			return nil, e
		}
		for _, r := range batch {
			if r.owned(u) && r.Private != nil && !seen[strings.ToLower(r.Full)] {
				list = append(list, r)
				seen[strings.ToLower(r.Full)] = true
			}
		}
		if len(batch) < 100 {
			return list, nil
		}
	}
	return nil, errors.New("仓库过多，无法安全载入完整清单")
}
func (s *Service) get(u User, k, name string) (Repo, error) {
	if k != "" && strings.Contains(name, k) {
		return Repo{}, errors.New("仓库名不能含令牌")
	}
	if !validSlug(name) {
		return Repo{}, errors.New("仓库名请用 1 至 80 个字母、数字、点、短横线或下划线；不要加 .git")
	}
	var r Repo
	e := s.request("GET", "/repos/"+u.Login+"/"+name, k, nil, &r)
	if e != nil {
		return r, e
	}
	if !r.owned(u) || !strings.EqualFold(r.Full, u.Login+"/"+name) {
		return r, errors.New("码云返回的仓库与目标不一致")
	}
	if r.Private == nil {
		return r, errors.New("码云未返回仓库可见性，请稍后重试")
	}
	return r, nil
}
func (s *Service) CreateEmptyWithVisibility(name, visibility string) error {
	if err := validateVisibility(visibility); err != nil {
		return err
	}
	name = strings.TrimSpace(name)
	u, k, e := s.begin(true)
	if e != nil {
		return e
	}
	defer s.done()
	_, e = s.get(u, k, name)
	if e == nil {
		return errors.New("该仓库已经存在")
	}
	if !errors.Is(e, missing) {
		return e
	}
	_, e = s.create(u, k, name, visibility, false)
	return e
}

func (s *Service) create(u User, k, name, visibility string, initialize bool) (Repo, error) {
	if err := validateVisibility(visibility); err != nil {
		return Repo{}, err
	}
	form := url.Values{
		"name": {name}, "path": {name},
		"private": {strconv.FormatBool(visibility == "private")}, "auto_init": {strconv.FormatBool(initialize)},
	}
	var r Repo
	if err := s.request("POST", "/user/repos", k, form, &r); err != nil {
		return Repo{}, err
	}
	if !strings.EqualFold(r.Full, u.Login+"/"+name) || r.visibility() != visibility {
		return Repo{}, errors.New("未能确认新仓库的地址或可见性，请在码云核对")
	}
	s.log(visibilityLabel(visibility) + "仓库已创建：" + r.Full)
	return r, nil
}

var preferredGit string

func executable() (string, error) {
	if preferredGit != "" {
		return preferredGit, nil
	}
	p, e := exec.LookPath("git")
	if e == nil {
		return p, nil
	}
	for _, root := range []string{os.Getenv("ProgramFiles"), os.Getenv("ProgramFiles(x86)"), os.Getenv("LOCALAPPDATA")} {
		if root == "" {
			continue
		}
		for _, suffix := range []string{"Git/cmd/git.exe", "Programs/Git/cmd/git.exe"} {
			p = filepath.Join(root, suffix)
			if st, e := os.Stat(p); e == nil && !st.IsDir() {
				return p, nil
			}
		}
	}
	return "", errors.New("没找到 Git。Windows 请先安装 Git for Windows，再重新打开助手")
}
func askpass() bool {
	if os.Getenv("CLASSROOM_ASKPASS") != "1" || len(os.Args) != 2 {
		return false
	}
	key := askpassKey(os.Args[1])
	if key == "" {
		os.Exit(1)
	}
	fmt.Fprintln(os.Stdout, os.Getenv(key))
	return true
}

func askpassKey(prompt string) string {
	kind, rest, ok := strings.Cut(prompt, " for '")
	if !ok {
		return ""
	}
	address, suffix, ok := strings.Cut(rest, "'")
	if !ok || strings.TrimSpace(suffix) != ":" {
		return ""
	}
	u, err := url.Parse(address)
	if err != nil || u.Scheme != "https" || !strings.EqualFold(u.Host, "gitee.com") {
		return ""
	}
	switch kind {
	case "Username":
		return "CLASSROOM_USER"
	case "Password":
		return "CLASSROOM_PAT"
	default:
		return ""
	}
}
func gitEnv(u User, t string) []string {
	env := []string{}
	for _, v := range os.Environ() {
		key := strings.ToUpper(strings.SplitN(v, "=", 2)[0])
		if strings.HasPrefix(key, "GIT_") || strings.HasPrefix(key, "CLASSROOM_") || strings.HasPrefix(key, "GCM_") || strings.HasPrefix(key, "GITEE_OAUTH_") || key == "LC_ALL" {
			continue
		}
		env = append(env, v)
	}
	env = append(env, "LC_ALL=C", "GIT_TERMINAL_PROMPT=0", "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL="+os.DevNull)
	if t != "" {
		exe, _ := os.Executable()
		env = append(env, "GIT_ASKPASS="+exe, "CLASSROOM_ASKPASS=1", "CLASSROOM_USER="+u.Login, "CLASSROOM_PAT="+t)
	}
	return env
}
func sanitize(v, k string) string {
	if k != "" {
		v = strings.ReplaceAll(v, k, "[已隐藏]")
		v = strings.ReplaceAll(v, url.QueryEscape(k), "[已隐藏]")
	}
	v = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) && r != '\n' && r != '\t' {
			return -1
		}
		return r
	}, v)
	if len(v) > 1500 {
		return strings.ToValidUTF8(v[:1500], "") + "…"
	}
	return v
}
func (s *Service) git(dir string, u User, k string, args ...string) ([]byte, error) {
	return s.gitInput(dir, u, k, nil, args...)
}

// gitLogged 为操作记录中的 Git 步骤报告结果。
func (s *Service) gitLogged(dir string, u User, k, description string, args ...string) ([]byte, error) {
	switch gitSubcommand(args) {
	case "clone", "fetch", "push", "merge":
		s.log("正在执行：" + description)
	}
	out, err := s.git(dir, u, k, args...)
	s.logGitResult(description, err)
	return out, err
}

func (s *Service) logGitResult(description string, err error) {
	if s.update == nil {
		return
	}
	event := "classroom:git-success"
	if err != nil {
		event = "classroom:git-failure"
	}
	s.update(event, description)
}

// gitSubcommand 跳过应用会传给 Git 的全局选项。
func gitSubcommand(args []string) string {
	for len(args) > 0 {
		switch args[0] {
		case "-c":
			if len(args) < 2 {
				return ""
			}
			args = args[2:]
		case "--literal-pathspecs":
			args = args[1:]
		default:
			return args[0]
		}
	}
	return ""
}

func (s *Service) gitInput(dir string, u User, k string, input io.Reader, args ...string) ([]byte, error) {
	return s.gitCommand(context.Background(), dir, u, k, input, args...)
}

func (s *Service) gitCommand(parent context.Context, dir string, u User, k string, input io.Reader, args ...string) ([]byte, error) {
	path, e := executable()
	if e != nil {
		return nil, e
	}
	ctx, cancel := context.WithTimeout(parent, 4*time.Minute)
	defer cancel()
	full := []string{"-c", "credential.helper=", "-c", "http.followRedirects=false", "-c", "http.sslVerify=true", "-c", "core.hooksPath=" + os.DevNull, "-c", "core.fsmonitor=false", "-c", "gc.auto=0", "-c", "protocol.allow=never", "-c", "protocol.https.allow=always", "-c", "submodule.recurse=false", "-c", "push.followTags=false"}
	if remoteBase != "https://gitee.com" { // 仅测试环境：假远端是本地路径
		full = append(full, "-c", "protocol.file.allow=always")
	}
	if runtime.GOOS == "windows" {
		full = append(full, "-c", "http.sslBackend=schannel")
	}
	cmd := exec.CommandContext(ctx, path, append(full, args...)...)
	cmd.Dir = dir
	cmd.Env = gitEnv(u, k)
	cmd.Stdin = input
	cmd.WaitDelay = 2 * time.Second
	quietChild(cmd)
	var errbuf bytes.Buffer
	cmd.Stderr = &errbuf
	b, e := cmd.Output()
	if parent.Err() != nil {
		return b, parent.Err()
	}
	if ctx.Err() != nil {
		return b, errors.New("Git 操作超时。请核对本地和码云状态再重试")
	}
	if e != nil {
		return b, fmt.Errorf("Git %s 未完成：%s", gitSubcommand(args), sanitize(strings.TrimSpace(errbuf.String()), k))
	}
	return b, nil
}
func canonical(path string) (string, error) {
	path, e := filepath.Abs(path)
	if e != nil {
		return "", e
	}
	path, e = filepath.EvalSymlinks(path)
	if e != nil {
		return "", errors.New("找不到这个文件夹")
	}
	st, e := os.Stat(path)
	if e != nil || !st.IsDir() {
		return "", errors.New("请选择一个文件夹")
	}
	return path, nil
}
func workFolder(path string) (string, error) {
	if strings.TrimSpace(path) == "" {
		return "", errors.New("请先选择项目文件夹")
	}
	p, e := canonical(path)
	if e != nil {
		return "", e
	}
	if e := validateProjectFolder(p); e != nil {
		return "", e
	}
	return p, nil
}

func validateProjectFolder(p string) error {
	home, _ := os.UserHomeDir()
	for _, q := range []string{filepath.Dir(p), home, filepath.Join(home, "Desktop"), filepath.Join(home, "Documents"), filepath.Join(home, "Downloads")} {
		if strings.EqualFold(p, q) {
			return errors.New("请选择单独的项目文件夹，不要选择整个磁盘、桌面、文档或个人目录")
		}
	}
	return nil
}

func (s *Service) inspect(dir string) (bool, error) {
	return s.inspectContext(context.Background(), dir)
}

func (s *Service) inspectContext(ctx context.Context, dir string) (bool, error) {
	for p := dir; ; p = filepath.Dir(p) {
		git := filepath.Join(p, ".git")
		if st, e := os.Lstat(git); e == nil {
			if p != dir || !st.IsDir() || st.Mode()&os.ModeSymlink != 0 {
				return false, errors.New("请选择仓库根目录；暂不支持嵌套仓库、链接仓库或 Git 工作树")
			}
			// Reject executable config, includes, unsafe external destinations, and odd repository paths.
			cf, err := os.Lstat(filepath.Join(git, "config"))
			if err != nil || !cf.Mode().IsRegular() {
				return false, errors.New("仓库的 Git 配置不是普通文件")
			}

			b, e := s.gitCommand(ctx, dir, User{}, "", nil, "config", "--local", "--no-includes", "--name-only", "--list")
			if e != nil {
				return false, e
			}
			for _, v := range strings.Fields(strings.ToLower(string(b))) {
				if strings.HasPrefix(v, "remote.") && (strings.HasSuffix(v, ".url") || strings.HasSuffix(v, ".fetch") || strings.HasSuffix(v, ".pushurl")) {
					continue
				}
				if strings.HasPrefix(v, "branch.") || strings.HasPrefix(v, "user.") {
					continue
				}
				switch v {
				case "core.repositoryformatversion", "core.filemode", "core.bare", "core.logallrefupdates", "core.ignorecase", "core.precomposeunicode", "core.symlinks", "core.longpaths", "core.autocrlf", "core.quotepath":
					continue
				}
				return false, errors.New("该仓库有自定义 Git 配置，请用助手重新下载一个副本后操作")
			}
			if _, e = os.Lstat(filepath.Join(git, "config.worktree")); !os.IsNotExist(e) {
				return false, errors.New("当前仓库使用额外的本地配置，请重新下载")
			}
			if _, e = os.Lstat(filepath.Join(git, "commondir")); !os.IsNotExist(e) {
				return false, errors.New("当前仓库使用共享的 Git 目录，请重新下载")
			}
			if _, e = os.Lstat(filepath.Join(git, "objects", "info", "alternates")); e == nil {
				return false, errors.New("当前仓库使用共享对象目录，请重新下载")
			}
			return true, nil
		} else if !os.IsNotExist(e) {
			return false, errors.New("无法读取项目文件夹")
		}
		if p == filepath.Dir(p) {
			break
		}
	}
	return false, nil
}
func (s *Service) verifyOrigin(p string, u User, n string) error {
	b, e := s.git(p, u, "", "config", "--local", "--get-all", "remote.origin.url")
	expected := remoteURL(u, n)
	got := strings.TrimSpace(string(b))
	if e != nil || (!strings.EqualFold(got, expected) && !strings.EqualFold(got, strings.TrimSuffix(expected, ".git"))) {
		return errors.New("本地仓库未与所填的码云仓库配对，请核对仓库名，或先下载该仓库")
	}
	return nil
}
func writeDefaultExcludes(path string) error {
	return os.WriteFile(path, []byte(".DS_Store\n.venv/\nvenv/\n__pycache__/\nnode_modules/\n.idea/\n.vscode/\n.pytest_cache/\n.ipynb_checkpoints/\n"), 0600)
}
func (s *Service) gitFiles(dir string, existing bool) ([]string, error) {
	args := []string{"status", "--porcelain=v1", "-z", "--untracked-files=all", "--no-renames"}
	if !existing {
		tmp, e := os.MkdirTemp("", "classroom-preview-")
		if e != nil {
			return nil, e
		}
		defer os.RemoveAll(tmp)
		if _, e = s.git(tmp, User{}, "", "init", "-b", "main"); e != nil {
			return nil, e
		}
		gd := filepath.Join(tmp, ".git")
		if e = writeDefaultExcludes(filepath.Join(gd, "info", "exclude")); e != nil {
			return nil, e
		}
		args = append([]string{"--git-dir=" + gd, "--work-tree=" + dir}, args...)
	}
	b, e := s.git(dir, User{}, "", args...)

	if e != nil {
		return nil, e
	}
	var files []string
	for _, p := range strings.Split(string(b), "\x00") {
		if len(p) >= 4 {
			if p[0] == 'U' || p[1] == 'U' || p[:2] == "AA" || p[:2] == "DD" {
				return nil, errors.New("本地有未解决的合并冲突，请先处理冲突再继续")
			}
			files = append(files, p[3:])
		}
	}
	return files, nil
}
func checkFiles(dir string, files []string, k string) error {
	if len(files) > 150 {
		return errors.New("待处理文件超过 150 个，请用 .gitignore 排除缓存或大型目录")
	}
	for _, f := range files {
		if secrets.MatchString(f) || (k != "" && strings.Contains(f, k)) {
			return errors.New("发现疑似凭据文件，请把它排除后再上传")
		}
		p := filepath.Join(dir, filepath.FromSlash(f))
		st, e := os.Lstat(p)
		if os.IsNotExist(e) {
			continue
		}
		if e != nil || !st.Mode().IsRegular() {
			return errors.New("待上传清单含链接、嵌套仓库或特殊文件")
		}
		rp, e := filepath.EvalSymlinks(p)
		if e != nil || rp != p {
			return errors.New("待上传清单含经过链接的文件")
		}
		if st.Size() > 47<<20 {
			return errors.New("有文件超过 47 MiB，请从项目目录移出大文件")
		}
		data, e := os.ReadFile(p)
		if e != nil {
			return errors.New("无法检查待上传文件")
		}
		if k != "" && bytes.Contains(data, []byte(k)) {
			return errors.New("项目文件中发现当前令牌，请移除并更换令牌")
		}
	}
	return nil
}

var remoteBase = "https://gitee.com" // 测试可指向本地目录

func remoteURL(u User, n string) string { return remoteBase + "/" + u.Login + "/" + n + ".git" }
func (s *Service) PreviewUpload(dir, name string) (Preview, error) {
	u, k, e := s.begin(true)
	if e != nil {
		return Preview{}, e
	}
	defer s.done()
	return s.preview(u, k, dir, strings.TrimSpace(name))
}
func (s *Service) hasRemotes(p string) (bool, error) {
	b, e := s.git(p, User{}, "", "remote")
	return len(bytes.TrimSpace(b)) > 0, e
}

func (s *Service) inspectLocal(dir, k string) (string, bool, []string, error) {
	p, e := workFolder(dir)
	if e != nil {
		return "", false, nil, e
	}
	existing, e := s.inspect(p)
	if e != nil {
		return "", false, nil, e
	}
	files, e := s.gitFiles(p, existing)
	if e != nil {
		return "", false, nil, e
	}
	if e = checkFiles(p, files, k); e != nil {
		return "", false, nil, e
	}
	if files == nil {
		files = []string{}
	}
	return p, existing, files, nil
}

func (s *Service) PreviewSave(dir string) ([]string, error) {
	_, k, e := s.begin(true)
	if e != nil {
		return nil, e
	}
	defer s.done()
	_, _, files, e := s.inspectLocal(dir, k)
	return files, e
}

func (s *Service) SaveLocal(dir, message string, confirmed []string) error {
	u, k, e := s.begin(true)
	if e != nil {
		return e
	}
	defer s.done()
	p, existing, files, e := s.inspectLocal(dir, k)
	if e != nil {
		return e
	}
	if !equalList(files, confirmed) {
		return errors.New("文件清单已变化，请重新确认")
	}
	if len(files) == 0 {
		return errors.New("没有需要保存的文件改动")
	}
	if e = checkMessage(message, k); e != nil {
		return e
	}
	if !existing {
		if e = s.initLocal(p, u, "main"); e != nil {
			return e
		}
	}
	return s.commitFiles(p, u, files, message)
}

func (s *Service) History(dir string) (string, error) {
	_, k, e := s.begin(false)
	if e != nil {
		return "", e
	}
	defer s.done()
	p, e := workFolder(dir)
	if e != nil {
		return "", e
	}
	existing, e := s.inspect(p)
	if e != nil {
		return "", e
	}
	if !existing {
		return "", nil
	}
	if _, e = s.git(p, User{}, "", "rev-parse", "--verify", "HEAD"); e != nil {
		return "", nil
	}
	b, e := s.gitLogged(p, User{}, "", "git log｜查看本地最近 10 个版本", "log", "-10", "--date=short", "--format=%h%x00%cd%x00%an%x00%cn%x00%P%x00%s")
	if e != nil {
		return "", e
	}
	var history []string
	for _, row := range strings.Split(string(b), "\n") {
		fields := strings.SplitN(row, "\x00", 6)
		if len(fields) != 6 {
			continue
		}
		actor := "提交作者 · " + fields[2]
		// Git 的合并提交有至少两个父提交。
		if strings.Contains(fields[4], " ") {
			actor = "合并者 · " + fields[3]
		}
		line := fmt.Sprintf("%s  %s  %s  %s", fields[0], fields[1], actor, fields[5])
		history = append(history, sanitize(line, k))
	}
	return strings.Join(history, "\n"), nil
}

func checkMessage(message, k string) error {
	if k != "" && strings.Contains(message, k) {
		return errors.New("提交说明不能含令牌")
	}
	if len(message) > 300 {
		return errors.New("提交说明太长，请缩至 300 字节")
	}
	return nil
}

func (s *Service) initLocal(p string, u User, branch string) error {
	if _, e := s.git(p, u, "", "check-ref-format", "refs/heads/"+branch); e != nil {
		return errors.New("仓库默认分支无效，请在码云上核对仓库设置")
	}
	if _, e := s.gitLogged(p, u, "", "git init｜将当前项目文件夹设为本地仓库", "init", "-b", branch); e != nil {
		return e
	}
	return writeDefaultExcludes(filepath.Join(p, ".git", "info", "exclude"))
}

func (s *Service) preview(u User, k, dir, n string) (Preview, error) {
	p, e := workFolder(dir)
	if e != nil {
		return Preview{}, e
	}
	is, e := s.inspect(p)
	if e != nil {
		return Preview{}, e
	}
	owner := u
	if is {
		owner = s.groupOwnerForUpload(p, u, n)
	}
	remote, e := s.get(owner, k, n)
	absent := errors.Is(e, missing)
	if absent && !strings.EqualFold(owner.Login, u.Login) {
		return Preview{}, errors.New("小组仓库不可访问，请向组长确认权限")
	}
	if e != nil && !absent {
		return Preview{}, e
	}
	hasRemote := false
	if is {
		hasRemote, e = s.hasRemotes(p)
		if e != nil {
			return Preview{}, e
		}
	}
	if !hasRemote && !absent && !remote.Empty {
		ref, err := s.git(p, u, k, "ls-remote", "--heads", remoteURL(owner, n))
		if err != nil {
			return Preview{}, err
		}
		if len(ref) > 0 {
			return Preview{}, fmt.Errorf("已有同名仓库 %s/%s。若本机已有该仓库，请点「打开本机副本」。否则先下载到其他位置，核对差异后把需要的文件复制进下载目录，再上传", owner.Login, n)
		}
	}
	if hasRemote {
		if err := s.verifyOrigin(p, owner, n); err != nil {
			return Preview{}, err
		}
	}
	files, e := s.gitFiles(p, is)
	if e != nil {
		return Preview{}, e
	}
	if e = checkFiles(p, files, k); e != nil {
		return Preview{}, e
	}
	if files == nil {
		files = []string{}
	}
	visibility := remote.visibility()
	if absent {
		visibility = "private"
	}
	return Preview{Files: files, Create: absent, Target: owner.Login + "/" + n, Branch: remote.Branch, Visibility: visibility}, nil
}

// UploadConfirmed 上传前复核目标、可见性和文件清单。
func (s *Service) UploadConfirmed(dir, n, message string, confirmed Preview) error {
	if _, _, ok := repoParts(confirmed.Target); !ok {
		return errors.New("请先确认目标仓库")
	}
	if err := validateVisibility(confirmed.Visibility); err != nil {
		return err
	}
	u, k, e := s.begin(true)
	if e != nil {
		return e
	}
	defer s.done()
	n = strings.TrimSpace(n)
	p, e := workFolder(dir)
	if e != nil {
		return e
	}
	preview, e := s.preview(u, k, p, n)
	if e != nil {
		return e
	}
	if preview.Create != confirmed.Create || !equalList(preview.Files, confirmed.Files) ||
		!strings.EqualFold(preview.Target, confirmed.Target) {
		return errors.New("仓库或文件清单已变化，请重新确认")
	}
	if !preview.Create && preview.Visibility != confirmed.Visibility {
		return errors.New("仓库可见性与确认时不一致，请重新预览")
	}
	owner := s.groupOwnerForUpload(p, u, n)
	if !strings.EqualFold(preview.Target, owner.Login+"/"+n) {
		return errors.New("目标仓库已变化，请重新确认")
	}
	isGroup := s.isActiveGroup(owner, n)
	if isGroup {
		if e = s.groupReady(p, u, k, owner, n, preview.Branch); e != nil {
			return e
		}
	}
	if e = checkMessage(message, k); e != nil {
		return e
	}
	is, e := s.inspect(p)
	if e != nil {
		return e
	}
	if !is {
		if len(preview.Files) == 0 {
			return errors.New("该文件夹没有可上传文件")
		}
		startBranch := preview.Branch
		if startBranch == "" {
			startBranch = "main"
		}
		if e = s.initLocal(p, u, startBranch); e != nil {
			return e
		}
	}
	if e = s.commitFiles(p, u, preview.Files, message); e != nil {
		return e
	}
	hasRemote, e := s.hasRemotes(p)
	if e != nil {
		return e
	}
	if _, e = s.git(p, u, "", "rev-parse", "--verify", "HEAD"); e != nil {
		return errors.New("没有可上传的本地提交")
	}
	branch := "main"
	if preview.Create {
		if _, e = s.create(u, k, n, confirmed.Visibility, false); e != nil {
			return e
		}
	}
	r, e := s.get(owner, k, n)
	if e != nil {
		return e
	}
	if r.visibility() != confirmed.Visibility {
		return errors.New("仓库可见性与确认时不一致，请重新预览")
	}
	if r.Branch != "" {
		branch = r.Branch
	}

	if _, e = s.git(p, u, "", "check-ref-format", "refs/heads/"+branch); e != nil {
		return errors.New("仓库默认分支无效，请在码云上核对仓库设置")
	}
	description := "git push｜把提交上传到已确认的" + visibilityLabel(confirmed.Visibility) + "仓库"
	if _, e = s.gitLogged(p, u, k, description, "push", "--no-verify", "--no-recurse-submodules", remoteURL(owner, n), "HEAD:refs/heads/"+branch); e != nil {
		return fmt.Errorf("%w。若远端已有新提交，先选择「下载最新版本」", e)
	}
	if !hasRemote {
		if _, e = s.git(p, u, "", "remote", "add", "origin", remoteURL(owner, n)); e != nil {
			return errors.New("项目已上传，但本地未能记住仓库地址。请从码云另存一份后再更新")
		}
		// Keep the tracked remote branch explicit even if its name differs from local main.
		current, err := s.git(p, u, "", "symbolic-ref", "--quiet", "--short", "HEAD")
		if err == nil {
			ref := strings.TrimSpace(string(current))
			if _, err = s.git(p, u, "", "config", "--local", "branch."+ref+".remote", "origin"); err == nil {
				_, _ = s.git(p, u, "", "config", "--local", "branch."+ref+".merge", "refs/heads/"+branch)
			}
		}
	}
	s.log("上传成功：" + owner.Login + "/" + n)
	kind := "personal"
	if isGroup {
		kind = "group"
	}
	if err := s.registerPairing(p, n, kind, true); err != nil {
		s.log(err.Error())
	}
	return nil
}
func (s *Service) commitFiles(p string, u User, files []string, message string) error {
	var e error
	if len(files) > 0 {
		a := append([]string{"--literal-pathspecs", "add", "-A", "--"}, files...)
		if _, e = s.gitLogged(p, u, "", "git add｜暂存已确认的文件改动", a...); e != nil {
			return e
		}
		b, e := s.git(p, u, "", "ls-files", "--stage")
		if e != nil {
			return e
		}
		for _, row := range strings.Split(string(b), "\n") {
			if strings.HasPrefix(row, "160000 ") {
				return errors.New("检测到嵌套仓库，未提交或上传")
			}
		}
		staged, e := s.git(p, u, "", "diff", "--cached", "--name-only", "-z", "--no-renames")
		if e != nil {
			return e
		}
		approved := map[string]bool{}
		for _, f := range files {
			approved[f] = true
		}
		for _, f := range strings.Split(string(staged), "\x00") {
			if f != "" && !approved[f] {
				return errors.New("暂存区有未确认的文件，请重新检查")
			}
		}
		if len(staged) > 0 {
			if strings.TrimSpace(message) == "" {
				message = "更新项目"
			}
			if _, e = s.gitLogged(p, u, "", "git commit｜保存已暂存的文件改动", append(identArgs(u), "commit", "-m", message)...); e != nil {
				return e
			}
		}
	}
	return nil
}
func equalList(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	m := map[string]int{}
	for _, x := range a {
		m[x]++
	}
	for _, x := range b {
		m[x]--
		if m[x] < 0 {
			return false
		}
	}
	return true
}

// FolderInfo reads local configuration without moving files or contacting Gitee.
func (s *Service) FolderInfo(dir string) (FolderInfo, error) {
	u, _, e := s.begin(false)
	if e != nil {
		return FolderInfo{}, e
	}
	defer s.done()
	return s.folderInfo(u, dir)
}

func (s *Service) folderInfo(u User, dir string) (FolderInfo, error) {
	p, e := workFolder(dir)
	if e != nil {
		return FolderInfo{}, e
	}
	out := FolderInfo{Path: p, Kind: "new"}
	local, e := s.inspect(p)
	if e != nil || !local {
		return out, e
	}
	out.Kind = "unlinked"
	if ref, err := s.git(p, u, "", "symbolic-ref", "--quiet", "--short", "HEAD"); err == nil {
		out.Branch = sanitize(strings.TrimSpace(string(ref)), "")
	}
	has, e := s.hasRemotes(p)
	if e != nil {
		return out, e
	}
	if !has {
		out.Kind = "local"
		return out, nil
	}
	b, e := s.git(p, u, "", "config", "--local", "--get-all", "remote.origin.url")
	if e != nil {
		return out, nil
	}
	owner, n := s.scopedOrigin(u, strings.TrimSpace(string(b)))
	out.Repo = n
	if out.Repo != "" {
		out.Kind = "paired"
		out.Remote = owner.Login + "/" + n
	}
	return out, nil
}

func pairedName(u User, origin string) string {
	prefix := remoteBase + "/" + u.Login + "/"
	if u.Login == "" || !strings.HasPrefix(strings.ToLower(origin), strings.ToLower(prefix)) {
		return ""
	}
	n := origin[len(prefix):]
	if strings.HasSuffix(strings.ToLower(n), ".git") {
		n = n[:len(n)-4]
	}
	if !validSlug(n) {
		return ""
	}
	return n
}

// PlanDownload previews the repository-named child directories without writing to them.
func (s *Service) PlanDownload(parent string, names []string) ([]DownloadResult, error) {
	if strings.TrimSpace(parent) == "" {
		return nil, errors.New("请选择保存位置")
	}
	p, e := canonical(parent)
	if e != nil {
		return nil, e
	}
	if len(names) < 1 || len(names) > 30 {
		return nil, errors.New("每次请选择 1 至 30 个仓库")
	}
	rows := make([]DownloadResult, 0, len(names))
	for _, n := range names {
		if !validSlug(n) {
			return nil, errors.New("存在无效的仓库名")
		}
		rows = append(rows, DownloadResult{Repo: n, Destination: filepath.Join(p, n)})
	}
	return rows, nil
}

func (s *Service) Download(parent string, names []string) ([]DownloadResult, error) {
	u, k, e := s.begin(true)
	if e != nil {
		return nil, e
	}
	defer s.done()
	if len(names) < 1 || len(names) > 30 {
		return nil, errors.New("每次请选择 1 至 30 个仓库")
	}
	if strings.TrimSpace(parent) == "" {
		return nil, errors.New("请选择保存位置")
	}
	p, e := canonical(parent)
	if e != nil {
		return nil, e
	}
	results := make([]DownloadResult, 0, len(names))
	for _, n := range names {
		row := DownloadResult{Repo: sanitize(n, k)}
		r, err := s.get(u, k, n)
		if err == nil {
			row = s.rememberDownload(s.downloadRepo(p, u, k, r), r)
		} else {
			row.Reason = err.Error()
		}
		if row.Reason != "" {
			s.log(row.Repo + "：" + row.Reason)
		}
		results = append(results, row)
	}
	return results, nil
}

func (s *Service) downloadRepo(p string, u User, k string, r Repo) DownloadResult {
	owner, n, _ := repoParts(r.Full)
	address := User{Login: owner}
	target := filepath.Join(p, n)
	row := DownloadResult{Repo: n, Destination: target}
	if e := validateProjectFolder(target); e != nil {
		row.Reason = e.Error()
		return row
	}
	if st, e := os.Lstat(target); e == nil {
		if st.IsDir() {
			if is, err := s.inspect(target); err == nil && is && s.verifyOrigin(target, address, n) == nil {
				row.CanUpdate = true
				return row
			}
		}
		row.Reason = "所选位置有同名文件或文件夹，无法确认它属于这个仓库。请选择其他保存位置。"
		return row
	} else if !os.IsNotExist(e) {
		row.Reason = "无法访问保存位置，请换一个允许写入的目录。"
		return row
	}
	b, e := s.git(p, u, k, "ls-remote", "--heads", remoteURL(address, n))
	if e != nil {
		row.Reason = e.Error()
		return row
	}
	if len(b) == 0 {
		row.Reason = "仓库还没有提交，请先上传项目。"
		return row
	}
	if e := os.Mkdir(target, 0755); e != nil {
		row.Reason = "无法新建文件夹。请选择其他保存位置，不会覆盖同名文件夹。"
		return row
	}
	if _, e = s.gitLogged(p, u, k, "git clone｜下载 "+r.Full, "clone", "--no-recurse-submodules", "--", remoteURL(address, n), target); e != nil {
		_ = os.Remove(target)
		row.Reason = e.Error() + "。若留下文件夹，请核对后再重试。"
		return row
	}
	s.log("下载完成：" + target)
	row.Path = target
	return row
}
func (s *Service) Status(dir string) error {
	_, _, e := s.begin(false)
	if e != nil {
		return e
	}
	defer s.done()
	p, e := workFolder(dir)
	if e != nil {
		return e
	}
	is, e := s.inspect(p)
	if e != nil {
		return e
	}
	if !is {
		s.log("这个文件夹还不是 Git 仓库，可以直接首次上传。")
		return nil
	}
	b, e := s.git(p, User{}, "", "status", "--short", "--branch")
	description := "git status｜查看当前分支与文件改动"
	if output := sanitize(strings.TrimRight(string(b), "\r\n"), ""); e == nil && output != "" {
		description += "\n" + output
	}
	s.logGitResult(description, e)
	return e
}

// Pull uses the local origin to identify the private Gitee repository.
func (s *Service) Pull(dir string) (string, error) {
	u, k, e := s.begin(true)
	if e != nil {
		return "", e
	}
	defer s.done()
	p, e := s.checkedWorkRepo(dir)
	if e != nil {
		return "", e
	}
	if e := s.fetchLatest(p, u, k); e != nil {
		return "", e
	}
	return s.applyFetched(p, u)
}

func (s *Service) checkedWorkRepo(dir string) (string, error) {
	p, e := workFolder(dir)
	if e != nil {
		return "", e
	}
	local, e := s.inspect(p)
	if e != nil {
		return "", e
	}
	if !local {
		return "", errors.New("这个文件夹不是已下载的仓库，请选择「从码云下载」")
	}
	return p, nil
}

// fetchLatest 取回默认分支；调用方须持有 busy 并先检查仓库。
func (s *Service) fetchLatest(p string, u User, k string) error {
	origin, e := s.git(p, u, "", "config", "--local", "--get-all", "remote.origin.url")
	owner, n := s.scopedOrigin(u, strings.TrimSpace(string(origin)))
	if e != nil || n == "" {
		return errors.New("这个文件夹未连接个人仓库或当前小组。请先连接小组，或选已下载的项目目录")
	}
	b, e := s.git(p, u, "", "status", "--porcelain")
	if e != nil {
		return e
	}
	if len(b) > 0 {
		return errors.New("本机还有改动。请先点「仅保存到本机」，再点「下载最新版本」。")
	}
	r, e := s.get(owner, k, n)
	if e != nil {
		return e
	}
	if r.Branch == "" {
		return errors.New("码云仓库还没有默认分支")
	}
	if _, e = s.git(p, u, "", "check-ref-format", "refs/heads/"+r.Branch); e != nil {
		return errors.New("码云仓库的默认分支无效")
	}
	branch, e := s.git(p, u, "", "symbolic-ref", "--quiet", "--short", "HEAD")
	if e != nil {
		return errors.New("当前没有可同步的本地分支")
	}
	localName := strings.TrimSpace(string(branch))
	if localName != r.Branch {
		owner, oe := s.git(p, u, "", "config", "--local", "--get", "branch."+localName+".remote")
		ref, re := s.git(p, u, "", "config", "--local", "--get", "branch."+localName+".merge")
		if oe != nil || re != nil || strings.TrimSpace(string(owner)) != "origin" || strings.TrimSpace(string(ref)) != "refs/heads/"+r.Branch {
			return errors.New("当前分支不是该项目的同步分支。请从码云下载新副本，或请仓库管理员核对分支")
		}
	}
	if _, e = s.gitLogged(p, u, k, "git fetch｜检查码云上有没有新的提交", "fetch", "--no-tags", remoteURL(owner, n), "refs/heads/"+r.Branch); e != nil {
		return e
	}
	return nil
}

func (s *Service) applyFetched(p string, u User) (string, error) {
	b, e := s.git(p, u, "", "rev-list", "--left-right", "--count", "HEAD...FETCH_HEAD")
	if e != nil {
		return "", e
	}
	count := strings.Fields(string(b))
	if len(count) != 2 {
		return "", errors.New("无法比较本地和码云的提交")
	}
	switch {
	case count[0] == "0" && count[1] == "0":
		return "已经是最新版。本地文件未改动。", nil
	case count[1] == "0":
		return "", errors.New("本地有尚未上传的提交，码云没有新版本。请使用「上传项目」")
	case count[0] != "0":
		return "", errors.New("本地和码云各有新的提交，未自动合并。可先下载一份新副本，再核对两边的改动")
	}
	if _, e = s.gitLogged(p, u, "", "git merge --ff-only｜更新本地文件，不覆盖有冲突的提交", "merge", "--ff-only", "FETCH_HEAD"); e != nil {
		return "", e
	}
	return "本地项目已更新。", nil
}
