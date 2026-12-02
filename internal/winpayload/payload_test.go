package winpayload

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"testing"
	"testing/fstest"
)

func TestResolveUsesEmbeddedPackageInsteadOfSidecarOrNetwork(t *testing.T) {
	vendor, work := t.TempDir(), t.TempDir()
	data := []byte("embedded")
	hash := sha256.Sum256(data)
	p := Package{Name: "git.zip", SHA256: hex.EncodeToString(hash[:]), MaxBytes: 64}
	if err := os.WriteFile(filepath.Join(vendor, p.Name), []byte("sidecar"), 0600); err != nil {
		t.Fatal(err)
	}
	bundle := fstest.MapFS{p.Name: &fstest.MapFile{Data: data}}
	path, err := Resolve(bundle, p, vendor, work, func(string) error {
		t.Fatal("embedded build must not use the network")
		return nil
	})
	if err != nil || path != filepath.Join(work, p.Name) {
		t.Fatalf("staging path %q: %v", path, err)
	}
	staged, err := os.ReadFile(path)
	if err != nil || string(staged) != "embedded" {
		t.Fatalf("staged unexpected package: %q %v", staged, err)
	}
}

func TestBrokenEmbeddedPackageDoesNotUseNetworkOrLeavePartialFile(t *testing.T) {
	vendor, work := t.TempDir(), t.TempDir()
	hash := sha256.Sum256([]byte("abc"))
	p := Package{Name: "webview.exe", SHA256: hex.EncodeToString(hash[:]), MaxBytes: 3}
	fixtures := map[string]fs.FS{
		"missing":  fstest.MapFS{},
		"oversize": fstest.MapFS{p.Name: &fstest.MapFile{Data: []byte("too large")}},
		"tampered": fstest.MapFS{p.Name: &fstest.MapFile{Data: []byte("abd")}},
	}
	for name, bundle := range fixtures {
		t.Run(name, func(t *testing.T) {
			_, err := Resolve(bundle, p, vendor, work, func(string) error {
				t.Fatal("must not download as fallback in an embedded build")
				return nil
			})
			if err == nil {
				t.Fatal("broken bundle was accepted")
			}
			if _, err := os.Stat(filepath.Join(work, p.Name)); !errors.Is(err, fs.ErrNotExist) {
				t.Fatalf("partial file left by failed staging: %v", err)
			}
		})
	}
}

func TestResolveCompactBuildUsesSidecarThenOptionalDownload(t *testing.T) {
	vendor, work := t.TempDir(), t.TempDir()
	p := Package{Name: "git.zip", MaxBytes: 64}
	path := filepath.Join(vendor, p.Name)
	if err := os.WriteFile(path, []byte("sidecar"), 0600); err != nil {
		t.Fatal(err)
	}
	fetch := func(dest string) error { return os.WriteFile(dest, []byte("download"), 0600) }
	if got, err := Resolve(nil, p, vendor, work, fetch); got != path || err != nil {
		t.Fatalf("sidecar should be used: %q %v", got, err)
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	got, err := Resolve(nil, p, vendor, work, fetch)
	if err != nil || got != filepath.Join(work, p.Name) {
		t.Fatalf("compact build did not download: %q %v", got, err)
	}
}

func TestVerifyRejectsAlteredAndOversizePackages(t *testing.T) {
	path := filepath.Join(t.TempDir(), "fixture")
	original := []byte("original")
	hash := sha256.Sum256(original)
	p := Package{Name: "fixture", SHA256: hex.EncodeToString(hash[:]), MaxBytes: int64(len(original))}
	for _, tc := range []struct {
		data []byte
		ok   bool
	}{{original, true}, {[]byte("modified"), false}, {[]byte("larger than original"), false}} {
		if err := os.WriteFile(path, tc.data, 0600); err != nil {
			t.Fatal(err)
		}
		if err := Verify(path, p); (err == nil) != tc.ok {
			t.Fatalf("unexpected verification for %q: %v", tc.data, err)
		}
	}
}
