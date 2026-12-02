package classroom

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestReleaseNotices(t *testing.T) {
	handler := WithReleaseNotices(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	}))
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, httptest.NewRequest(http.MethodGet, ReleaseNoticesPath, nil))
	if response.Code != http.StatusOK || response.Header().Get("Content-Type") != "text/plain; charset=utf-8" {
		t.Fatalf("许可响应状态或类型错误: %d %v", response.Code, response.Header())
	}
	files, err := filepath.Glob("packaging/ThirdPartyNotices/*.txt")
	if err != nil || len(files) == 0 {
		t.Fatalf("没有第三方许可文件: %v", err)
	}
	for _, path := range append([]string{"LICENSE"}, files...) {
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		label := strings.TrimPrefix(filepath.ToSlash(path), "packaging/")
		section := append([]byte(label+"\n\n"), data...)
		if !bytes.Contains(response.Body.Bytes(), section) {
			t.Errorf("响应缺少完整许可: %s", path)
		}
	}
	for _, notice := range []string{
		"ThirdPartyNotices/Wails-webviewloader.txt\n\nISC License (ISC)",
		"ThirdPartyNotices/Wails-go-common-file-dialog.txt\n\nMIT License",
	} {
		if !bytes.Contains(response.Body.Bytes(), []byte(notice)) {
			t.Errorf("响应缺少 Windows 组件许可: %q", notice)
		}
	}
	other := httptest.NewRecorder()
	handler.ServeHTTP(other, httptest.NewRequest(http.MethodGet, "/wails/runtime.js", nil))
	if other.Code != http.StatusNoContent {
		t.Fatalf("其他资源未交给原处理器: %d", other.Code)
	}
}
