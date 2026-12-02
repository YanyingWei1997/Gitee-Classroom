package main

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestWebViewRuntimeRejectsSelectedBrokenDLL(t *testing.T) {
	base := t.TempDir()
	runtimePath := filepath.Join(base, "120.0.0.0")
	dll := filepath.Join(runtimePath, "EBWebView", "x64", "EmbeddedBrowserWebView.dll")
	if err := os.MkdirAll(filepath.Dir(dll), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(dll, []byte("invalid PE"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := probeWebViewRuntime(base, runtimePath); err == nil || errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("present but broken DLL must stop runtime selection: %v", err)
	}
}

func TestWebViewRuntimeCanFallBackWhenDLLIsMissing(t *testing.T) {
	base := t.TempDir()
	if _, err := probeWebViewRuntime(base, filepath.Join(base, "120.0.0.0")); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("missing DLL must allow fallback: %v", err)
	}
}

func TestWebViewRuntimeAcceptsAMD64Install(t *testing.T) {
	base := t.TempDir()
	runtimePath := filepath.Join(base, "120.0.0.0")
	dll := filepath.Join(runtimePath, "EBWebView", "x64", "EmbeddedBrowserWebView.dll")
	if err := os.MkdirAll(filepath.Dir(dll), 0700); err != nil {
		t.Fatal(err)
	}
	fixture, err := os.ReadFile(filepath.Join(runtime.GOROOT(), "src", "debug", "pe", "testdata", "gcc-amd64-mingw-exec"))
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{dll, filepath.Join(runtimePath, "msedgewebview2.exe")} {
		if err := os.WriteFile(path, fixture, 0600); err != nil {
			t.Fatal(err)
		}
	}
	if version, err := probeWebViewRuntime(base, runtimePath); err != nil || version != "120.0.0.0" {
		t.Fatalf("valid runtime not selected: %q: %v", version, err)
	}
}
