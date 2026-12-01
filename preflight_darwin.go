package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

const xcodeSelect = "/usr/bin/xcode-select"

func macGit() string {
	pathGit, _ := exec.LookPath("git")
	// Finder 启动时的 PATH 不一定包含开发工具目录。
	candidates := []string{pathGit, "/opt/homebrew/bin/git", "/usr/local/bin/git", "/opt/local/bin/git"}
	developerDir, _ := commandOutput(4*time.Second, xcodeSelect, "-p")
	// 不调用 /usr/bin/git 占位程序，避免未经同意弹出系统安装界面。
	return selectMacGit(candidates, strings.TrimSpace(string(developerDir)), filepath.EvalSymlinks, probeGitVersion)
}

func environmentCheck() bool {
	if len(os.Args) != 2 || os.Args[1] != "--check-environment" {
		return false
	}
	if macGit() == "" {
		fmt.Fprintln(os.Stderr, "Git：未就绪。请重新打开码云助手，并按提示打开 Apple 官方安装窗口。")
		os.Exit(1)
	}
	fmt.Fprintln(os.Stdout, "Git：就绪。")
	return true
}

func preflight() bool {
	if git := macGit(); git != "" {
		preferredGit = git
		return true
	}
	err := confirmGitInstall(func() bool {
		result, err := commandOutput(0, "/usr/bin/osascript", "-e",
			`button returned of (display dialog "未找到可用的 Git。点「安装 Git」打开 Apple 官方安装窗口，按提示安装命令行工具。安装完成后，重新打开码云助手。" with title "码云助手 · 环境检查" buttons {"取消", "安装 Git"} default button "安装 Git" cancel button "取消" with icon caution)`)
		return err == nil && strings.TrimSpace(string(result)) == "安装 Git"
	}, func() error {
		_, err := commandOutput(0, xcodeSelect, "--install")
		return err
	})
	if err != nil {
		_, _ = commandOutput(2*time.Minute, "/usr/bin/osascript", "-e",
			`display dialog "无法打开 Apple 安装窗口。如果系统正在安装，请等待完成。否则，请联系管理员检查 Command Line Tools 或 Xcode。" with title "码云助手 · 环境检查" buttons {"知道了"} default button 1 with icon caution`)
	}
	return false
}

func startupError(error) {}
