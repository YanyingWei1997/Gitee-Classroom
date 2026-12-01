package main

import (
	"fmt"
	"os"
	"os/exec"

	"github.com/ebitengine/purego"
)

func linuxLibraryReady(names ...string) bool {
	for _, name := range names {
		handle, err := purego.Dlopen(name, purego.RTLD_NOW|purego.RTLD_LOCAL)
		if err == nil && handle != 0 {
			_ = purego.Dlclose(handle)
			return true
		}
	}
	return false
}

func linuxDependencies() (git string, gtk, webkit, desktop bool) {
	pathGit, _ := exec.LookPath("git")
	git = findUsableGit([]string{pathGit, "/usr/bin/git", "/usr/local/bin/git"}, probeGitVersion)
	// 与 Wails v3.1 的 purego 运行库清单保持一致；升级 Wails 时复核。
	gtk = linuxLibraryReady("libgtk-4.so.1", "libgtk-4.so") &&
		linuxLibraryReady("libglib-2.0.so.0", "libglib-2.0.so") &&
		linuxLibraryReady("libgobject-2.0.so.0", "libgobject-2.0.so") &&
		linuxLibraryReady("libgio-2.0.so.0", "libgio-2.0.so")
	webkit = linuxLibraryReady("libwebkitgtk-6.0.so.4", "libwebkitgtk-6.0.so") &&
		linuxLibraryReady("libjavascriptcoregtk-6.0.so.1", "libjavascriptcoregtk-6.0.so") &&
		linuxLibraryReady("libsoup-3.0.so.0", "libsoup-3.0.so")
	desktop = os.Getenv("DISPLAY") != "" || os.Getenv("WAYLAND_DISPLAY") != ""
	return
}

func environmentCheck() bool {
	if len(os.Args) != 2 || os.Args[1] != "--check-environment" {
		return false
	}
	report, ready := linuxCheckReport(linuxDependencies())
	fmt.Fprint(os.Stdout, report)
	if !ready {
		os.Exit(1)
	}
	return true
}

func preflight() bool {
	git, gtk, webkit, desktop := linuxDependencies()
	report, ready := linuxCheckReport(git, gtk, webkit, desktop)
	if !ready || !desktop {
		fmt.Fprint(os.Stderr, report)
		os.Exit(1)
	}
	preferredGit = git
	return true
}

func startupError(err error) {
	fmt.Fprintf(os.Stderr, "无法初始化码云助手。请运行 --check-environment，确认图形运行库的版本受支持。\n%v\n", err)
}
