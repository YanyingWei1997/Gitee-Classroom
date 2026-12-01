//go:build darwin || linux

package main

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

func findUsableGit(candidates []string, probe func(string) bool) string {
	seen := make(map[string]bool, len(candidates))
	for _, path := range candidates {
		if !filepath.IsAbs(path) || seen[path] {
			continue
		}
		seen[path] = true
		if probe(path) {
			return path
		}
	}
	return ""
}

func selectMacGit(candidates []string, developerDir string, resolve func(string) (string, error), probe func(string) bool) string {
	isAppleShim := func(path string) bool { return strings.EqualFold(filepath.Clean(path), "/usr/bin/git") }
	paths := make([]string, 0, len(candidates)+1)
	for _, candidate := range candidates {
		if !filepath.IsAbs(candidate) || isAppleShim(candidate) {
			continue
		}
		if path, err := resolve(candidate); err == nil && !isAppleShim(path) {
			paths = append(paths, path)
		}
	}
	if filepath.IsAbs(developerDir) {
		if path, err := resolve(filepath.Join(developerDir, "usr/bin/git")); err == nil && !isAppleShim(path) {
			paths = append(paths, path)
		}
	}
	return findUsableGit(paths, probe)
}

func confirmGitInstall(confirm func() bool, install func() error) error {
	if !confirm() {
		return nil
	}
	return install()
}

func probeGitVersion(path string) bool {
	info, err := os.Stat(path)
	if err != nil || !info.Mode().IsRegular() {
		return false
	}
	data, err := commandOutput(4*time.Second, path, "--version")
	return err == nil && strings.HasPrefix(string(data), "git version ")
}

func commandOutput(timeout time.Duration, path string, args ...string) ([]byte, error) {
	ctx := context.Background()
	if timeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, timeout)
		defer cancel()
	}
	cmd := exec.CommandContext(ctx, path, args...)
	// 自检和安装子进程不需要应用的凭据或用户 Git 配置。
	cmd.Env = gitEnv(User{}, "")
	cmd.WaitDelay = time.Second
	return cmd.Output()
}

func linuxCheckReport(git string, gtk, webkit, desktop bool) (string, bool) {
	var report strings.Builder
	report.WriteString("码云助手 · Linux 环境检查\n")
	for _, item := range []struct {
		name  string
		ready bool
	}{{"Git", git != ""}, {"GTK4", gtk}, {"WebKitGTK 6.0", webkit}} {
		status := "未就绪"
		if item.ready {
			status = "就绪"
		}
		report.WriteString(item.name + "：" + status + "\n")
	}
	ready := git != "" && gtk && webkit
	if !ready {
		report.WriteString("\n请使用你的发行版的软件源安装，或请管理员预装。\n" +
			"  Debian 13 / 支持 WebKitGTK 6.0 的 Ubuntu：sudo apt install git libgtk-4-1 libwebkitgtk-6.0-4\n" +
			"  Fedora：sudo dnf install git gtk4 webkitgtk6.0\n" +
			"  Arch Linux：sudo pacman -S git gtk4 webkitgtk-6.0\n" +
			"安装完成后重新运行检查。\n")
	}
	if !desktop {
		report.WriteString("当前没有检测到图形桌面会话；检查可在终端运行，打开软件需要桌面会话。\n")
	}
	return report.String(), ready
}
