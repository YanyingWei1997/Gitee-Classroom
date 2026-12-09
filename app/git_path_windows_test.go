package main

import (
	"os"
	"path/filepath"
	"testing"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

func TestRegisterGitPathPreservesRegistryTypeAndContents(t *testing.T) {
	keyName := `Software\GiteeClassroomTest-` + filepath.Base(filepath.Dir(t.TempDir()))
	key, exists, err := registry.CreateKey(registry.CURRENT_USER, keyName, registry.QUERY_VALUE|registry.SET_VALUE)
	if err != nil {
		t.Fatal(err)
	}
	if exists {
		key.Close()
		t.Fatal("test registry key already exists")
	}
	t.Cleanup(func() {
		key.Close()
		if err := registry.DeleteKey(registry.CURRENT_USER, keyName); err != nil {
			t.Error(err)
		}
	})

	const directory = `C:\Gitee Classroom\MinGit\cmd`
	check := func(want string, wantType uint32) {
		t.Helper()
		if err := registerGitPath(key, directory); err != nil {
			t.Fatal(err)
		}
		got, kind, err := key.GetStringValue("Path")
		if err != nil || kind != wantType || got != want {
			t.Fatalf("Path = (%q, %d, %v), want (%q, %d, nil)", got, kind, err, want, wantType)
		}
	}
	check(directory, registry.SZ)
	readOnly, err := registry.OpenKey(registry.CURRENT_USER, keyName, registry.QUERY_VALUE)
	if err != nil {
		t.Fatal(err)
	}
	defer readOnly.Close()
	if _, _, changed, err := gitPathUpdate(readOnly, directory); err != nil || changed {
		t.Fatalf("expected existing Git to be recognized with read-only access: changed = %v, %v", changed, err)
	}
	if err := registerGitPath(readOnly, directory); err != nil {
		t.Fatalf("existing registration required write access: %v", err)
	}

	t.Setenv("GITEE_PATH_TEST_ROOT", `C:\Gitee Classroom`)
	if err := key.SetExpandStringValue("Path", `%GITEE_PATH_TEST_ROOT%\Tools;D:\Python`); err != nil {
		t.Fatal(err)
	}
	check(`C:\Gitee Classroom\MinGit\cmd;%GITEE_PATH_TEST_ROOT%\Tools;D:\Python`, registry.EXPAND_SZ)
	check(`C:\Gitee Classroom\MinGit\cmd;%GITEE_PATH_TEST_ROOT%\Tools;D:\Python`, registry.EXPAND_SZ)

	// 启动终端的临时变量不会出现在新登录的 Windows 环境中。
	if err := key.SetExpandStringValue("Path", `D:\Python;%GITEE_PATH_TEST_ROOT%\MinGit\cmd`); err != nil {
		t.Fatal(err)
	}
	check(`C:\Gitee Classroom\MinGit\cmd;D:\Python;%GITEE_PATH_TEST_ROOT%\MinGit\cmd`, registry.EXPAND_SZ)

	profile, err := windows.GetCurrentProcessToken().GetUserProfileDirectory()
	if err != nil {
		t.Fatal(err)
	}
	if err := key.SetExpandStringValue("Path", `%USERPROFILE%\Tools\Git\cmd`); err != nil {
		t.Fatal(err)
	}
	if err := registerGitPath(key, filepath.Join(profile, `Tools\Git\cmd`)); err != nil {
		t.Fatal(err)
	}
	got, _, err := key.GetStringValue("Path")
	if err != nil || got != `%USERPROFILE%\Tools\Git\cmd` {
		t.Fatalf("saved profile alias was not preserved: %q, %v", got, err)
	}
}

func TestAddGitToProcessPath(t *testing.T) {
	const directory = `C:\Gitee Classroom\MinGit\cmd`
	const existing = `D:\Python;C:\Windows\System32`
	t.Setenv("PATH", existing)
	for range 2 {
		if err := addGitToProcessPath(directory); err != nil {
			t.Fatal(err)
		}
		if got := os.Getenv("PATH"); got != directory+";"+existing {
			t.Fatalf("process PATH = %q", got)
		}
	}
}

func TestGitCheckNeedsPathRegistration(t *testing.T) {
	const systemGit = `C:\Program Files\Git\cmd\git.exe`
	cache := t.TempDir()
	managedGit := filepath.Join(cache, minGitInstallPrefix+"test", "cmd", "git.exe")
	if !(gitCheck{path: managedGit, onPath: true}).needsPathRegistration(cache) {
		t.Fatal("a managed Git inherited from a temporary PATH still needs persistent registration")
	}
	if (gitCheck{path: systemGit, onPath: true}).needsPathRegistration(cache) {
		t.Fatal("a system Git already on PATH should not be added to the user PATH")
	}
	if !(gitCheck{path: systemGit}).needsPathRegistration(cache) {
		t.Fatal("a detected Git absent from PATH should be registered")
	}
}
