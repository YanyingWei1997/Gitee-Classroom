//go:build darwin || linux

package main

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestFindUsableGitSkipsAndFallsBack(t *testing.T) {
	var tried []string
	git := findUsableGit([]string{"", "git", "/usr/bin/git", "/usr/bin/git", "/opt/homebrew/bin/git"}, func(path string) bool {
		tried = append(tried, path)
		return strings.HasPrefix(path, "/opt/homebrew/")
	})
	if git != "/opt/homebrew/bin/git" || !reflect.DeepEqual(tried, []string{"/usr/bin/git", "/opt/homebrew/bin/git"}) {
		t.Fatalf("git=%q, checked=%v", git, tried)
	}
	if git := findUsableGit([]string{"/usr/bin/git"}, func(string) bool { return false }); git != "" {
		t.Fatalf("unexpected Git: %q", git)
	}
}

func TestSelectMacGitNeverProbesAppleShim(t *testing.T) {
	const shim = "/usr/bin/git"
	for _, candidate := range []string{shim, "/USR/BIN/git", "/custom/git"} {
		git := selectMacGit([]string{candidate}, "", func(path string) (string, error) {
			if path == "/custom/git" {
				return shim, nil
			}
			return path, nil
		}, func(path string) bool {
			t.Fatalf("unexpected probe of %q", path)
			return true
		})
		if git != "" {
			t.Fatalf("unexpected Git: %q", git)
		}
	}
	if git := selectMacGit([]string{shim}, "/Library/Developer/CommandLineTools", func(path string) (string, error) {
		return path, nil
	}, func(path string) bool {
		return path == "/Library/Developer/CommandLineTools/usr/bin/git"
	}); git != "/Library/Developer/CommandLineTools/usr/bin/git" {
		t.Fatalf("developer Git not found: %q", git)
	}
}

func TestGitProbeUsesRestrictedEnvironment(t *testing.T) {
	t.Setenv("GITEE_OAUTH_CLIENT_SECRET", "placeholder-for-test")
	t.Setenv("CLASSROOM_PAT", "placeholder-for-test")
	path := filepath.Join(t.TempDir(), "git")
	const script = `#!/bin/sh
[ "$1" = --version ] && [ -z "$GITEE_OAUTH_CLIENT_SECRET" ] && [ -z "$CLASSROOM_PAT" ] || exit 1
printf 'git version 2.54.0\n'
`
	if err := os.WriteFile(path, []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	if !probeGitVersion(path) {
		t.Fatal("probe failed with sanitized environment")
	}
}

func TestConfirmGitInstall(t *testing.T) {
	calls := 0
	installErr := errors.New("installer failed")
	install := func() error { calls++; return installErr }
	if err := confirmGitInstall(func() bool { return false }, install); err != nil || calls != 0 {
		t.Fatalf("decline: calls=%d, err=%v", calls, err)
	}
	if err := confirmGitInstall(func() bool { return true }, install); !errors.Is(err, installErr) || calls != 1 {
		t.Fatalf("confirm: calls=%d, err=%v", calls, err)
	}
}

func TestLinuxCheckReportsAllMissingItems(t *testing.T) {
	text, ready := linuxCheckReport("", false, false, false)
	if ready {
		t.Fatal("reported ready without dependencies")
	}
	for _, item := range []string{"Git：未就绪", "GTK4：未就绪", "WebKitGTK 6.0：未就绪", "apt install", "dnf install", "pacman -S", "图形桌面"} {
		if !strings.Contains(text, item) {
			t.Errorf("missing %q in report", item)
		}
	}
	text, ready = linuxCheckReport("/usr/bin/git", true, true, false)
	if !ready || strings.Contains(text, "apt install") || !strings.Contains(text, "图形桌面") {
		t.Fatalf("headless diagnostics: ready=%t, text=%q", ready, text)
	}
}
