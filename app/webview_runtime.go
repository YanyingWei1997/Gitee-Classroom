package main

import (
	"debug/pe"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// probeWebViewRuntime 仅在 Wails 会跳过本项时返回 ErrNotExist。
func probeWebViewRuntime(exeDir, registeredPath string) (string, error) {
	version, _, _ := strings.Cut(filepath.Base(registeredPath), " ")
	parts := strings.Split(version, ".")
	if len(parts) > 4 {
		return "", fs.ErrNotExist
	}
	var parsed [4]int32
	for i, part := range parts {
		value, err := strconv.ParseInt(part, 10, 32)
		if err != nil {
			return "", fs.ErrNotExist
		}
		parsed[i] = int32(value)
	}
	// Wails v3.1.0 从 86.0.616.0 起会选用此 DLL。
	minimum := [4]int32{86, 0, 616, 0}
	for i, value := range parsed {
		if value == minimum[i] {
			continue
		}
		if value < minimum[i] {
			return "", fs.ErrNotExist
		}
		break
	}
	path := registeredPath
	if !filepath.IsAbs(path) {
		path = filepath.Join(exeDir, path)
	}
	dllPath := filepath.Join(path, "EBWebView", "x64", "EmbeddedBrowserWebView.dll")
	if _, err := os.Stat(dllPath); err != nil {
		return "", err
	}
	if !filepath.IsAbs(registeredPath) || len(parts) != 4 || parsed[0] < 110 {
		return "", errors.New("所选安装的登记路径不完整或版本太旧")
	}
	dll, err := pe.Open(dllPath)
	if err != nil {
		return "", fmt.Errorf("所选安装的 x64 DLL 无法读取：%v", err)
	}
	defer dll.Close()
	if dll.Machine != pe.IMAGE_FILE_MACHINE_AMD64 {
		return "", errors.New("所选安装的 DLL 不是 x64")
	}
	if info, err := os.Stat(filepath.Join(path, "msedgewebview2.exe")); err != nil || !info.Mode().IsRegular() {
		return "", errors.New("所选安装的 WebView2 程序缺失或不可访问")
	}
	return version, nil
}
