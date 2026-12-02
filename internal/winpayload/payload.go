package winpayload

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
)

const (
	GitName        = "MinGit-2.56.1.2-64-bit.zip"
	GitSHA256      = "e9a9cad9be796c049d2bf709aadb728d85615011675b8e0c67548bda66f30d28"
	WebView2Name   = "MicrosoftEdgeWebView2RuntimeInstallerX64.exe"
	WebView2SHA256 = "45769d66809a9652050f8a91ab5329881b65cc4123fe7c733841deefbef91bf6"
)

type Package struct {
	Name     string
	SHA256   string
	MaxBytes int64
}

func Git() Package {
	return Package{Name: GitName, SHA256: GitSHA256, MaxBytes: 90 << 20}
}

func WebView2() Package {
	return Package{Name: WebView2Name, SHA256: WebView2SHA256, MaxBytes: 400 << 20}
}

func Verify(path string, p Package) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	return VerifyReader(f, p)
}

// VerifyReader 校验已打开的安装包，调用方可继续使用相同的句柄。
func VerifyReader(r io.Reader, p Package) error {
	return copyPackage(io.Discard, r, p)
}

// Resolve 有内置包时不读同目录离线包，也不允许网络回退。
func Resolve(bundle fs.FS, p Package, offline, scratch string, fetch func(string) error) (string, error) {
	dest := filepath.Join(scratch, p.Name)
	if bundle != nil {
		if err := stage(bundle, dest, p); err != nil {
			return "", fmt.Errorf("无法准备内置的 %s：%w", p.Name, err)
		}
		return dest, nil
	}
	local := filepath.Join(offline, p.Name)
	if info, err := os.Stat(local); err == nil {
		if !info.Mode().IsRegular() {
			return "", fmt.Errorf("%s 不是文件", local)
		}
		return local, nil
	} else if !errors.Is(err, fs.ErrNotExist) {
		return "", err
	}
	if err := fetch(dest); err != nil {
		return "", err
	}
	return dest, nil
}

func stage(bundle fs.FS, dest string, p Package) error {
	source, err := bundle.Open(p.Name)
	if err != nil {
		return err
	}
	defer source.Close()
	file, err := os.OpenFile(dest, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return err
	}
	err = errors.Join(copyPackage(file, source, p), file.Close())
	if err != nil {
		_ = os.Remove(dest)
	}
	return err
}

func copyPackage(w io.Writer, r io.Reader, p Package) error {
	h := sha256.New()
	n, err := io.Copy(io.MultiWriter(w, h), io.LimitReader(r, p.MaxBytes+1))
	if err != nil {
		return err
	}
	if n == 0 || n > p.MaxBytes {
		return fmt.Errorf("%s 大小异常", p.Name)
	}
	if hex.EncodeToString(h.Sum(nil)) != p.SHA256 {
		return fmt.Errorf("%s 的 SHA-256 与固定版本不匹配", p.Name)
	}
	return nil
}
