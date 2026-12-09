package main

import (
	"archive/zip"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"
	"unsafe"

	"classroom.local/gitee/internal/winpayload"
	"github.com/wailsapp/wails/v3/pkg/application"
	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

const gitZip = winpayload.GitName
const webviewFile = winpayload.WebView2Name
const minGitInstallPrefix = "mingit-2.56.1.2-"

var gitMirrors = []string{
	"https://mirrors.tuna.tsinghua.edu.cn/github-release/git-for-windows/git/LatestRelease/" + gitZip,
	"https://mirror.nju.edu.cn/github-release/git-for-windows/git/LatestRelease/" + gitZip,
	"https://github.com/git-for-windows/git/releases/download/v2.56.1.windows.2/" + gitZip,
}
var msgBox = windows.NewLazySystemDLL("user32.dll").NewProc("MessageBoxW")

func message(s string, style uintptr) uintptr {
	title, _ := windows.UTF16PtrFromString("码云助手 · 环境自检")
	body, _ := windows.UTF16PtrFromString(s)
	r, _, _ := msgBox.Call(0, uintptr(unsafe.Pointer(body)), uintptr(unsafe.Pointer(title)), style)
	return r
}

type gitCheck struct {
	path, source, version string
	onPath                bool
}

func (g gitCheck) needsPathRegistration(cache string) bool {
	if !g.onPath {
		return true
	}
	// 便携 Git 可能来自临时继承的 PATH，先只读核对持久登记。
	cmd := filepath.Dir(g.path)
	root := filepath.Dir(cmd)
	return strings.EqualFold(filepath.Base(cmd), "cmd") &&
		strings.EqualFold(filepath.Dir(root), cache) &&
		strings.HasPrefix(strings.ToLower(filepath.Base(root)), minGitInstallPrefix) &&
		!userGitPathRegistered(cmd)
}

func gitProbe(p string) (string, error) {
	if p == "" {
		return "", errors.New("未找到 Git")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 9*time.Second)
	defer cancel()
	call := func(dir string, a ...string) ([]byte, error) {
		c := exec.CommandContext(ctx, p, a...)
		c.Dir = dir
		c.Env = gitEnv(User{}, "")
		quietChild(c)
		return c.Output()
	}
	b, e := call("", "--version")
	if e != nil {
		return "", errors.New("Git 程序无法执行（可能缺文件或被机房策略限制）")
	}
	version := strings.TrimSpace(strings.TrimPrefix(string(b), "git version "))
	parts := strings.Split(version, ".")
	if len(parts) < 2 {
		return "", errors.New("无法读取 Git 版本")
	}
	major, _ := strconv.Atoi(parts[0])
	minor, _ := strconv.Atoi(parts[1])
	if !(major > 2 || major == 2 && minor >= 30) {
		return "", errors.New("Git 需要 2.30 或更新版本")
	}
	d, e := os.MkdirTemp("", "gitee-git-self-check-")
	if e != nil {
		return "", errors.New("无法写入临时目录，不能验证 Git")
	}
	defer os.RemoveAll(d)
	if _, e = call(d, "-c", "core.hooksPath="+os.DevNull, "init", "-b", "main", "--template="); e != nil {
		return "", errors.New("Git 可以显示版本，但不能创建测试仓库")
	}
	if _, e = call(d, "-c", "core.fsmonitor=false", "status", "--porcelain"); e != nil {
		return "", errors.New("Git 可以显示版本，但不能读取测试仓库")
	}
	return version, nil
}

func findWorkingGit(cache string) (gitCheck, error) {
	seen := map[string]bool{}
	issue := errors.New("未找到可用的 Git")
	probe := func(path, source string, onPath bool) (gitCheck, bool) {
		key := strings.ToLower(path)
		if seen[key] {
			return gitCheck{}, false
		}
		if info, err := os.Stat(path); err != nil || !info.Mode().IsRegular() {
			return gitCheck{}, false
		}
		seen[key] = true
		version, err := gitProbe(path)
		if err != nil {
			issue = err
			return gitCheck{}, false
		}
		return gitCheck{path: path, source: source, version: version, onPath: onPath}, true
	}
	for _, dir := range filepath.SplitList(os.Getenv("PATH")) {
		if !filepath.IsAbs(dir) {
			continue
		}
		if git, ok := probe(filepath.Join(dir, "git.exe"), "PATH 中的 Git", len(seen) == 0); ok {
			return git, nil
		}
	}
	for _, root := range []string{os.Getenv("ProgramFiles"), os.Getenv("ProgramFiles(x86)"), os.Getenv("LOCALAPPDATA")} {
		if root == "" {
			continue
		}
		for _, suffix := range []string{"Git/cmd/git.exe", "Programs/Git/cmd/git.exe"} {
			if git, ok := probe(filepath.Join(root, suffix), "系统 Git", false); ok {
				return git, nil
			}
		}
	}
	cacheMatches, _ := filepath.Glob(filepath.Join(cache, minGitInstallPrefix+"*", "cmd", "git.exe"))
	for _, path := range cacheMatches {
		if git, ok := probe(path, "助手便携 Git", false); ok {
			return git, nil
		}
	}
	return gitCheck{}, issue
}

const webviewProduct = "{F3017226-FE2A-4295-8BDF-00C3A9A7E4C5}"

func webviewVersion() (string, error) {
	const key = `SOFTWARE\Microsoft\EdgeUpdate\ClientState\` + webviewProduct
	const client = `SOFTWARE\Microsoft\EdgeUpdate\Clients\` + webviewProduct
	exe, err := os.Executable()
	if err != nil {
		return "", err
	}
	registered := false
	for _, scope := range []struct {
		key   registry.Key
		label string
	}{{registry.LOCAL_MACHINE, "系统级"}, {registry.CURRENT_USER, "当前用户"}} {
		h, err := registry.OpenKey(scope.key, client, registry.QUERY_VALUE|registry.WOW64_32KEY)
		if err == nil {
			registered = true
			h.Close()
		}
		h, err = registry.OpenKey(scope.key, key, registry.READ|registry.WOW64_32KEY)
		if errors.Is(err, registry.ErrNotExist) {
			continue
		}
		if err != nil {
			return "", fmt.Errorf("无法读取 %s WebView2 登记：%w", scope.label, err)
		}
		registered = true
		path, _, err := h.GetStringValue("EBWebView")
		h.Close()
		if errors.Is(err, registry.ErrNotExist) || (err == nil && path == "") {
			continue
		}
		if err != nil {
			return "", fmt.Errorf("无法读取 %s WebView2 路径：%w", scope.label, err)
		}
		version, err := probeWebViewRuntime(filepath.Dir(exe), path)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return "", fmt.Errorf("%s WebView2 需要修复：%w", scope.label, err)
		}
		return version, nil
	}
	if registered {
		return "", errors.New("发现安装痕迹，但 x64 运行文件缺失、版本太旧或不匹配")
	}
	return "", errors.New("未发现 WebView2 Evergreen x64 的安装")
}

func winPaths() (string, string, error) {
	base := os.Getenv("LOCALAPPDATA")
	if !filepath.IsAbs(base) {
		return "", "", errors.New("当前账号没有可用的本地应用数据目录")
	}
	root := filepath.Join(base, "GiteeClassroom")
	return filepath.Join(root, "runtime"), filepath.Join(root, "WebView2"), nil
}

func probeProfile(profile string) error {
	if e := os.MkdirAll(profile, 0700); e != nil {
		return errors.New("当前账号不能创建 WebView2 数据目录")
	}
	f, e := os.CreateTemp(profile, ".permission-check-")
	if e != nil {
		return errors.New("当前账号不能写入 WebView2 数据目录")
	}
	name := f.Name()
	defer os.Remove(name)
	_, e = f.WriteString("check")
	if err := f.Close(); e == nil {
		e = err
	}
	if e != nil {
		return errors.New("当前账号不能写入 WebView2 数据目录")
	}
	return nil
}

func giteeReachability() string {
	c := &http.Client{Timeout: 6 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	rsp, e := c.Head("https://gitee.com/")
	if e != nil {
		return "连接失败，请核对机房网络、代理和证书。本项未使用私人令牌。"
	}
	defer rsp.Body.Close()
	return fmt.Sprintf("HTTPS 返回 %d。此检查只确认网络响应，不代表令牌有效。", rsp.StatusCode)
}

func environmentCheck() bool {
	if len(os.Args) != 2 || os.Args[1] != "--check-environment" {
		return false
	}
	cache, profile, pathErr := winPaths()
	var g gitCheck
	var ge error
	if pathErr == nil {
		g, ge = findWorkingGit(cache)
	} else {
		ge = pathErr
	}
	w, we := webviewVersion()
	gs := g.source + " " + g.version + "，已通过本地建库和读取测试"
	if ge != nil {
		gs = ge.Error()
	} else if !g.onPath {
		gs += "，当前进程的 PATH 未加载此 Git"
	}
	ws := "已找到 " + w + " x64 运行文件。实际界面启动仍需验证。"
	if we != nil {
		ws = we.Error()
	}
	ps := "可写"
	if pathErr != nil {
		ps = pathErr.Error()
	} else if e := probeProfile(profile); e != nil {
		ps = e.Error()
	}
	message("环境检查（不安装）\n\nGit： "+gs+"\nWebView2： "+ws+"\n界面数据目录： "+ps+"\n码云网络： "+giteeReachability(), 0x40)
	return true
}

func desktopOptions() application.WindowsOptions {
	_, p, _ := winPaths()
	return application.WindowsOptions{WebviewUserDataPath: p}
}

func startupError(err error) {
	var fatal *application.FatalError
	if errors.As(err, &fatal) {
		message("程序界面未能启动。可在 PowerShell 运行 .\\GiteeClassroom.exe --check-environment。若 WebView2 已安装仍打不开，请让机房管理员检查运行库和软件白名单。", 0x10)
	}
}
func allowedHost(host string, microsoft bool) bool {
	host = strings.ToLower(host)
	if microsoft {
		return host == "microsoft.com" || strings.HasSuffix(host, ".microsoft.com") || strings.HasSuffix(host, ".windowsupdate.com")
	}
	switch host {
	case "mirrors.tuna.tsinghua.edu.cn", "mirror.nju.edu.cn", "mirrors.nju.edu.cn", "github.com", "release-assets.githubusercontent.com", "objects.githubusercontent.com":
		return true
	}
	return false
}
func download(src, path string, max int64, ms bool) error {
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.DialContext = (&net.Dialer{Timeout: 8 * time.Second}).DialContext
	transport.TLSHandshakeTimeout = 8 * time.Second
	transport.ResponseHeaderTimeout = 16 * time.Second
	defer transport.CloseIdleConnections()
	client := &http.Client{Transport: transport, Timeout: 100 * time.Second, CheckRedirect: func(r *http.Request, after []*http.Request) error {
		if len(after) > 4 || r.URL.User != nil || r.URL.Scheme != "https" || !allowedHost(r.URL.Hostname(), ms) {
			return fmt.Errorf("下载跳转不在允许的来源列表")
		}
		return nil
	}}
	req, e := http.NewRequest("GET", src, nil)
	if e != nil || req.URL.User != nil || req.URL.Scheme != "https" || !allowedHost(req.URL.Hostname(), ms) {
		return fmt.Errorf("无效下载地址")
	}
	rsp, e := client.Do(req)
	if e != nil {
		return e
	}
	defer rsp.Body.Close()
	if rsp.StatusCode != 200 || rsp.ContentLength > max {
		return fmt.Errorf("文件下载不可用（%d）", rsp.StatusCode)
	}
	f, e := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0600)
	if e != nil {
		return e
	}
	n, e := io.Copy(f, io.LimitReader(rsp.Body, max+1))
	closeErr := f.Close()
	if e != nil || closeErr != nil || n > max || n == 0 || (rsp.ContentLength >= 0 && rsp.ContentLength != n) {
		return fmt.Errorf("下载不完整")
	}
	return nil
}
func pinned(p string) bool {
	return winpayload.Verify(p, winpayload.Git()) == nil
}
func installMinGit(src, root string) (string, error) {
	file, e := lockSetupPackage(src)
	if e != nil {
		return "", fmt.Errorf("无法保护待解压的 MinGit 包：%w", e)
	}
	defer file.Close()
	if e := winpayload.VerifyReader(file, winpayload.Git()); e != nil {
		return "", fmt.Errorf("MinGit 文件校验未通过：%w", e)
	}
	info, e := file.Stat()
	if e != nil {
		return "", e
	}
	z, e := zip.NewReader(file, info.Size())
	if e != nil {
		return "", e
	}
	if e := os.MkdirAll(root, 0700); e != nil {
		return "", e
	}
	d, e := os.MkdirTemp(root, minGitInstallPrefix)
	if e != nil {
		return "", e
	}
	success := false
	defer func() {
		if !success {
			_ = os.RemoveAll(d)
		}
	}()
	var sum uint64
	for _, entry := range z.File {
		name := strings.TrimSuffix(entry.Name, "/")
		if !filepath.IsLocal(filepath.FromSlash(name)) || strings.ContainsAny(name, "\\:") || (!entry.Mode().IsRegular() && !entry.FileInfo().IsDir()) {
			return "", fmt.Errorf("环境包含不支持的路径")
		}
		sum += entry.UncompressedSize64
		if sum > 600<<20 {
			return "", fmt.Errorf("环境包解压大小异常")
		}
		target := filepath.Join(d, filepath.FromSlash(name))
		if entry.FileInfo().IsDir() {
			if e = os.MkdirAll(target, 0700); e != nil {
				return "", e
			}
			continue
		}
		if e = os.MkdirAll(filepath.Dir(target), 0700); e != nil {
			return "", e
		}
		r, e := entry.Open()
		if e != nil {
			return "", e
		}
		f, e := os.OpenFile(target, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
		if e != nil {
			r.Close()
			return "", e
		}
		n, cerr := io.Copy(f, io.LimitReader(r, int64(entry.UncompressedSize64)+1))
		ferr := f.Close()
		r.Close()
		if cerr != nil || ferr != nil || n != int64(entry.UncompressedSize64) {
			return "", fmt.Errorf("解压失败")
		}
	}
	git := filepath.Join(d, "cmd", "git.exe")
	if _, e := gitProbe(git); e != nil {
		return "", fmt.Errorf("便携 Git 没能运行，可能受机房软件白名单限制")
	}
	success = true
	return git, nil
}
func verifyMicrosoft(path string) bool {
	ps := filepath.Join(os.Getenv("SystemRoot"), "System32", "WindowsPowerShell", "v1.0", "powershell.exe")
	ctx, cancel := context.WithTimeout(context.Background(), 35*time.Second)
	defer cancel()
	c := exec.CommandContext(ctx, ps, "-NoProfile", "-NonInteractive", "-Command", `$s=Get-AuthenticodeSignature -LiteralPath $env:CLASSROOM_WEBVIEW_INSTALLER; if($s.Status -eq 'Valid' -and $s.SignerCertificate.Subject -match '(^|,\s*)O=Microsoft Corporation(,|$)'){ exit 0 }; exit 1`)
	for _, v := range os.Environ() {
		if !strings.HasPrefix(strings.ToUpper(v), "CLASSROOM_WEBVIEW_INSTALLER=") {
			c.Env = append(c.Env, v)
		}
	}
	c.Env = append(c.Env, "CLASSROOM_WEBVIEW_INSTALLER="+path)
	quietChild(c)
	return c.Run() == nil
}
func preflight() bool {
	exe, e := os.Executable()
	if e != nil {
		return false
	}
	base := filepath.Dir(exe)
	offline := filepath.Join(base, "offline")
	cache, profile, e := winPaths()
	if e != nil {
		message(e.Error(), 0x10)
		return false
	}
	if e = probeProfile(profile); e != nil {
		message(e.Error()+"。请联系机房管理员。", 0x10)
		return false
	}
	_, webErr := webviewVersion()
	haveWeb := webErr == nil
	git, gitErr := findWorkingGit(cache)
	haveGit := gitErr == nil
	registerPath := haveGit && git.needsPathRegistration(cache)
	if haveGit {
		preferredGit = git.path
	}
	if haveWeb && haveGit && !registerPath {
		return true
	}
	mutexName, _ := windows.UTF16PtrFromString(`Local\GiteeClassroomEnvironmentSetup`)
	h, mutexErr := windows.CreateMutex(nil, true, mutexName)
	if h != 0 {
		defer windows.CloseHandle(h)
	}
	if mutexErr == windows.ERROR_ALREADY_EXISTS {
		message("正在配置环境，请等这一项结束，不用再点一次。", 0x40)
		return false
	}
	if mutexErr != nil {
		message("无法开始配置，请联系老师。", 0x10)
		return false
	}
	if haveWeb && haveGit {
		configureGitPath(git)
		return true
	}
	missing := ""
	if !haveGit {
		missing += "Git：" + gitErr.Error() + "\n"
	}
	if !haveWeb {
		missing += "WebView2：" + webErr.Error() + "\n"
	}
	bundle := windowsPayload()
	if bundle == nil || !haveWeb {
		note := "先用同目录 offline 中的离线包；没有时再尝试国内镜像或 Microsoft 官网。"
		if bundle != nil {
			note = "使用程序自带的安装包，不需要下载或手动解压。安装期间请勿反复双击。"
		}
		if !haveGit || registerPath {
			note += "\n配置时会将可用 Git 加入当前用户的 PATH。"
		}
		if message("检查发现以下问题：\n"+missing+"\n要现在配置吗？\n"+note, 0x24|0x100) != 6 {
			return false
		}
	}
	if registerPath {
		configureGitPath(git)
	}
	tmp, e := privateSetupDir()
	if e != nil {
		message("无法在当前用户目录创建安装暂存区，请联系机房管理员。", 0x10)
		return false
	}
	defer os.RemoveAll(tmp)
	if !haveGit {
		git, err := provisionWindowsGit(bundle, offline, tmp, cache)
		if err != nil {
			note := "请让机房管理员检查 Git 和软件白名单。"
			if bundle == nil {
				note = "请把已校验的 " + gitZip + " 放进 offline 文件夹，或让机房管理员预装 Git。"
			}
			message("Git 配置未完成："+err.Error()+"\n"+note, 0x10)
			return false
		}
		preferredGit = git
		configureGitPath(gitCheck{path: git})
	}
	if !haveWeb {
		if err := provisionWebView2(bundle, offline, tmp); err != nil {
			note := "请让机房管理员检查安装权限或预装 Evergreen x64。"
			if bundle == nil {
				note = "可将微软官方 " + webviewFile + " 放入 offline 文件夹，或请机房管理员预装。"
			}
			message("WebView2 配置未完成："+err.Error()+"\n"+note, 0x10)
			return false
		}
	}
	return true
}
