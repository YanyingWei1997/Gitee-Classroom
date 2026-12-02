package main

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os/exec"
	"time"

	"classroom.local/gitee/internal/winpayload"
)

func provisionWindowsGit(bundle fs.FS, offline, scratch, cache string) (string, error) {
	p := winpayload.Git()
	pkg, err := winpayload.Resolve(bundle, p, offline, scratch, func(dest string) error {
		for _, src := range gitMirrors {
			if err := download(src, dest, p.MaxBytes, false); err == nil && pinned(dest) {
				return nil
			}
		}
		return errors.New("未能下载并校验官方 MinGit")
	})
	if err != nil {
		return "", err
	}
	return installMinGit(pkg, cache)
}

func provisionWebView2(bundle fs.FS, offline, scratch string) error {
	p := winpayload.WebView2()
	pkg, err := winpayload.Resolve(bundle, p, offline, scratch, func(dest string) error {
		return download("https://go.microsoft.com/fwlink/p/?LinkId=2124701", dest, p.MaxBytes, true)
	})
	if err != nil {
		return err
	}
	locked, err := lockSetupPackage(pkg)
	if err != nil {
		return fmt.Errorf("无法保护待运行的 WebView2 安装器：%w", err)
	}
	defer locked.Close()
	if bundle != nil {
		if err := winpayload.VerifyReader(locked, p); err != nil {
			return err
		}
	} else if !verifyMicrosoft(pkg) {
		return errors.New("安装包没有通过 Microsoft 数字签名校验，不会执行")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 6*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, pkg, "/silent", "/install")
	quietChild(cmd)
	if err := cmd.Run(); err != nil {
		var processError *exec.ExitError
		switch {
		case ctx.Err() != nil:
			return errors.New("安装超时")
		case errors.As(err, &processError):
			return fmt.Errorf("安装返回代码 0x%08X", uint32(processError.ExitCode()))
		default:
			return errors.New("安装程序无法运行")
		}
	}
	if _, err := webviewVersion(); err != nil {
		return fmt.Errorf("安装器已退出，但复检未通过：%w", err)
	}
	return nil
}
