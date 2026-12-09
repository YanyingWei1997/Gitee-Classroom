package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

func gitPathUpdate(key registry.Key, directory string) (value string, kind uint32, changed bool, err error) {
	current, kind, err := key.GetStringValue("Path")
	if err != nil && !errors.Is(err, registry.ErrNotExist) {
		return "", kind, false, err
	}

	expanded := current
	if kind == registry.EXPAND_SZ {
		expanded, err = expandUserEnvironment(current)
		if err != nil {
			return "", kind, false, err
		}
	}
	updated, err := gitPathValue(current, filepath.SplitList(expanded), directory)
	return updated, kind, updated != current, err
}

func userGitPathRegistered(directory string) bool {
	key, err := registry.OpenKey(registry.CURRENT_USER, `Environment`, registry.QUERY_VALUE)
	if err != nil {
		return false
	}
	defer key.Close()
	_, _, changed, err := gitPathUpdate(key, directory)
	return err == nil && !changed
}

func registerGitPath(key registry.Key, directory string) error {
	updated, kind, changed, err := gitPathUpdate(key, directory)
	if err != nil || !changed {
		return err
	}
	if kind == registry.EXPAND_SZ {
		resolvedDir, err := expandUserEnvironment(directory)
		if err != nil {
			return err
		}
		if resolvedDir != directory {
			return errors.New("Git 目录中的百分号会被 Windows 解释为环境变量")
		}
		return key.SetExpandStringValue("Path", updated)
	}
	return key.SetStringValue("Path", updated)
}

func addGitToProcessPath(directory string) error {
	current := os.Getenv("PATH")
	updated, err := gitProcessPathValue(current, directory)
	if err != nil || updated == current {
		return err
	}
	return os.Setenv("PATH", updated)
}

func expandUserEnvironment(value string) (string, error) {
	if !strings.Contains(value, "%") {
		return value, nil
	}
	src, err := windows.UTF16PtrFromString(value)
	if err != nil {
		return "", err
	}
	var token windows.Token
	if err := windows.OpenProcessToken(windows.CurrentProcess(), windows.TOKEN_QUERY|windows.TOKEN_IMPERSONATE|windows.TOKEN_DUPLICATE, &token); err != nil {
		return "", err
	}
	defer token.Close()

	dest := make([]uint16, 32767)
	expand := windows.NewLazySystemDLL("userenv.dll").NewProc("ExpandEnvironmentStringsForUserW").Addr()
	ok, _, callErr := syscall.SyscallN(expand, uintptr(token), uintptr(unsafe.Pointer(src)), uintptr(unsafe.Pointer(&dest[0])), uintptr(len(dest)))
	if ok == 0 {
		return "", fmt.Errorf("无法展开当前用户的环境变量：%w", callErr)
	}
	return windows.UTF16ToString(dest), nil
}

func persistUserGitPath(directory string) error {
	if userGitPathRegistered(directory) {
		return nil
	}
	key, _, err := registry.CreateKey(registry.CURRENT_USER, `Environment`, registry.QUERY_VALUE|registry.SET_VALUE)
	if err != nil {
		return err
	}
	defer key.Close()
	return registerGitPath(key, directory)
}

func configureGitPath(git gitCheck) {
	directory := filepath.Dir(git.path)
	var processErr error
	if !git.onPath {
		processErr = addGitToProcessPath(directory)
	}
	if err := persistUserGitPath(directory); err != nil {
		message("Git 可运行，但未能写入当前用户的 PATH：\n"+err.Error()+"\n助手仍可使用 Git。若要在终端使用，请检查环境变量权限后重试。", 0x30)
		return
	}
	if processErr != nil {
		message("Git 已加入当前用户的 PATH，但当前进程的环境更新失败：\n"+processErr.Error(), 0x30)
	}

	// 通知 Explorer 刷新环境，以便新开的终端读取更新后的 PATH。
	const (
		hwndBroadcast   = 0xffff
		wmSettingChange = 0x001a
		smtoAbortIfHung = 0x0002
	)
	area, _ := windows.UTF16PtrFromString("Environment")
	send := windows.NewLazySystemDLL("user32.dll").NewProc("SendMessageTimeoutW").Addr()
	ok, _, _ := syscall.SyscallN(send, hwndBroadcast, wmSettingChange, 0, uintptr(unsafe.Pointer(area)), smtoAbortIfHung, 500, 0)
	if ok == 0 {
		message("Git 已加入当前用户的 PATH。若从开始菜单新开的终端仍找不到 Git，请注销 Windows 后重新登录。", 0x30)
	}
}
