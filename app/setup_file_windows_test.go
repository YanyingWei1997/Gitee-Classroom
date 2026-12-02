package main

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"golang.org/x/sys/windows"
)

func TestSetupPackageReadHandleBlocksChanges(t *testing.T) {
	path := filepath.Join(t.TempDir(), "package.exe")
	if err := os.WriteFile(path, []byte("example"), 0600); err != nil {
		t.Fatal(err)
	}
	locked, err := lockSetupPackage(path)
	if err != nil {
		t.Fatal(err)
	}
	defer locked.Close()
	if err := os.WriteFile(path, []byte("changed"), 0600); !errors.Is(err, windows.ERROR_SHARING_VIOLATION) {
		t.Fatalf("write while package is locked: %v", err)
	}
	if err := os.Rename(path, path+".old"); !errors.Is(err, windows.ERROR_SHARING_VIOLATION) {
		t.Fatalf("rename while package is locked: %v", err)
	}
}
