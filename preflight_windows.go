package main

import (
	"archive/zip"
	"context"
	"crypto/sha256"
	"debug/pe"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"
	"unsafe"

	"github.com/wailsapp/wails/v3/pkg/application"
	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

const gitZip = "MinGit-2.56.1.2-64-bit.zip"
const gitHash = "e9a9cad9be796c049d2bf709aadb728d85615011675b8e0c67548bda66f30d28"
const webviewFile = "MicrosoftEdgeWebView2RuntimeInstallerX64.exe"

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
	candidates := []gitCheck{}
	if p, e := exec.LookPath("git.exe"); e == nil && filepath.IsAbs(p) {
		candidates = append(candidates, gitCheck{path: p, source: "系统 Git"})
	}
	for _, root := range []string{os.Getenv("ProgramFiles"), os.Getenv("ProgramFiles(x86)"), os.Getenv("LOCALAPPDATA")} {
		if root == "" {
			continue
		}
		for _, suffix := range []string{"Git/cmd/git.exe", "Programs/Git/cmd/git.exe"} {
			p := filepath.Join(root, suffix)
			if st, e := os.Stat(p); e == nil && st.Mode().IsRegular() {
				candidates = append(candidates, gitCheck{path: p, source: "系统 Git"})
			}
		}
	}
	cacheMatches, _ := filepath.Glob(filepath.Join(cache, "mingit-2.56.1.2-*", "cmd", "git.exe"))
	for _, p := range cacheMatches {
		candidates = append(candidates, gitCheck{path: p, source: "助手便携 Git"})
	}
	seen := map[string]bool{}
	issue := errors.New("未找到可用的 Git")
	for _, c := range candidates {
		key := strings.ToLower(c.path)
		if seen[key] {
			continue
		}
		seen[key] = true
		v, e := gitProbe(c.path)
		if e == nil {
			c.version = v
			return c, nil
		}
		issue = e
	}
	return gitCheck{}, issue
}

const webviewProduct = "{F3017226-FE2A-4295-8BDF-00C3A9A7E4C5}"

func webviewVersion() (string, error) {
	const key = `SOFTWARE\Microsoft\EdgeUpdate\ClientState\` + webviewProduct
	const client = `SOFTWARE\Microsoft\EdgeUpdate\Clients\` + webviewProduct
	registered := false
	for _, root := range []registry.Key{registry.LOCAL_MACHINE, registry.CURRENT_USER} {
		h, e := registry.OpenKey(root, client, registry.QUERY_VALUE|registry.WOW64_32KEY)
		if e == nil {
			registered = true
			h.Close()
		}
		h, e = registry.OpenKey(root, key, registry.READ|registry.WOW64_32KEY)
		if e != nil {
			continue
		}
		registered = true
		path, _, _ := h.GetStringValue("EBWebView")
		h.Close()
		if !filepath.IsAbs(path) {
			continue
		}
		version := filepath.Base(path)
		parts := strings.Split(version, ".")
		if len(parts) != 4 {
			continue
		}
		major, _ := strconv.Atoi(parts[0])
		// The interface needs dialog and modern JavaScript; use Evergreen, not an Edge preview channel.
		if major < 110 {
			continue
		}
		dll, e := pe.Open(filepath.Join(path, "EBWebView", "x64", "EmbeddedBrowserWebView.dll"))
		if e != nil {
			continue
		}
		machine := dll.Machine
		dll.Close()
		if machine != pe.IMAGE_FILE_MACHINE_AMD64 {
			continue
		}
		if info, e := os.Stat(filepath.Join(path, "msedgewebview2.exe")); e != nil || !info.Mode().IsRegular() {
			continue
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
		message("程序界面未能启动。请先运行 Windows-环境检查.cmd。若 WebView2 已安装仍打不开，请让机房管理员检查运行库和软件白名单。", 0x10)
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
	f, e := os.Open(p)
	if e != nil {
		return false
	}
	defer f.Close()
	h := sha256.New()
	n, e := io.Copy(h, io.LimitReader(f, 90<<20))
	return e == nil && n < 90<<20 && fmt.Sprintf("%x", h.Sum(nil)) == gitHash
}
func installMinGit(src, root string) (string, error) {
	if !pinned(src) {
		return "", fmt.Errorf("MinGit 文件校验未通过")
	}
	if e := os.MkdirAll(root, 0700); e != nil {
		return "", e
	}
	d, e := os.MkdirTemp(root, "mingit-2.56.1.2-")
	if e != nil {
		return "", e
	}
	success := false
	defer func() {
		if !success {
			_ = os.RemoveAll(d)
		}
	}()
	z, e := zip.OpenReader(src)
	if e != nil {
		return "", e
	}
	defer z.Close()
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
	if haveGit {
		preferredGit = git.path
	}
	if haveWeb && haveGit {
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
	missing := ""
	if !haveGit {
		missing += "Git：" + gitErr.Error() + "\n"
	}
	if !haveWeb {
		missing += "WebView2：" + webErr.Error() + "\n"
	}
	if message("检查发现以下问题：\n"+missing+"\n要现在配置吗？\n先用同目录 offline 中的离线包；没有时再尝试国内镜像或 Microsoft 官网。不修改全局 Git 设置。", 0x24|0x100) != 6 {
		return false
	}
	tmp, e := os.MkdirTemp("", "gitee-classroom-setup-")
	if e != nil {
		message("无法写入临时目录，请找老师检查。", 0x10)
		return false
	}
	defer os.RemoveAll(tmp)
	if !haveGit {
		pkg := filepath.Join(offline, gitZip)
		if _, e = os.Stat(pkg); os.IsNotExist(e) {
			pkg = filepath.Join(tmp, gitZip)
			for _, src := range gitMirrors {
				if e = download(src, pkg, 90<<20, false); e == nil && pinned(pkg) {
					break
				}
			}
		}
		git, e := installMinGit(pkg, cache)
		if e != nil {
			message("Git 配置未完成："+e.Error()+"\n请把已校验的 "+gitZip+" 放进 offline 文件夹，或让机房管理员预装 Git。", 0x10)
			return false
		}
		preferredGit = git
	}
	if !haveWeb {
		pkg := filepath.Join(offline, webviewFile)
		if _, e = os.Stat(pkg); os.IsNotExist(e) {
			pkg = filepath.Join(tmp, webviewFile)
			if e = download("https://go.microsoft.com/fwlink/p/?LinkId=2124701", pkg, 400<<20, true); e != nil {
				message("未能下载 Microsoft WebView2。请把微软官方 x64 独立安装包放到 offline 文件夹，或让机房管理员预装。", 0x10)
				return false
			}
		}
		if !verifyMicrosoft(pkg) {
			message("WebView2 文件没有通过 Microsoft 数字签名校验，不会执行。请让老师核对官方离线包。", 0x10)
			return false
		}
		ctx, cancel := context.WithTimeout(context.Background(), 6*time.Minute)
		defer cancel()
		c := exec.CommandContext(ctx, pkg, "/silent", "/install")
		quietChild(c)
		if e = c.Run(); e != nil {
			detail := "安装程序无法运行"
			var processError *exec.ExitError
			if ctx.Err() != nil {
				detail = "安装超时"
			} else if errors.As(e, &processError) {
				detail = fmt.Sprintf("安装返回代码 0x%08X", uint32(processError.ExitCode()))
			}
			message("WebView2："+detail+"。请让机房管理员检查安装权限或预装运行库。", 0x10)
			return false
		}
		if _, e = webviewVersion(); e != nil {
			message("WebView2 安装器已退出，但复检未通过："+e.Error()+"。请让机房管理员修复或预装 Evergreen x64。", 0x10)
			return false
		}
	}
	return true
}
