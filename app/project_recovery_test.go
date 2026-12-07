package main

import (
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func recoveryService(t *testing.T) (*Service, string) {
	t.Helper()
	base := fakeRemote(t)
	s := mock(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/user":
			io.WriteString(w, `{"login":"student1","id":1}`)
		case "/repos/student1/lab-01":
			io.WriteString(w, `{"name":"lab-01","full_name":"student1/lab-01","private":true,"default_branch":"main"}`)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	})
	remote := bareRepo(t, s, base, "student1", "lab-01")
	if _, err := s.Login(tokenA); err != nil {
		t.Fatal(err)
	}
	return s, remote
}

func TestDownloadReopensPersonalCopyAfterLogout(t *testing.T) {
	s, remote := recoveryService(t)
	parent := t.TempDir()
	rows, err := s.Download(parent, []string{"lab-01"})
	if err != nil || len(rows) != 1 || rows[0].Path == "" {
		t.Fatal(rows, err)
	}
	path := rows[0].Path
	write(t, path, "README.md", "student's edit")
	head := localGit(t, s, path, "rev-parse", "HEAD")

	if err := s.approveExit(); err != nil {
		t.Fatal(err)
	}
	reopened := newService()
	reopened.base, reopened.store = s.base, newSessionStore(s.store.path)
	if restored := reopened.Resume(); restored.Mode != "home" {
		t.Fatal(restored)
	}
	if cards := reopened.HomeStatus().Cards; len(cards) != 1 || cards[0].Path != path || cards[0].Local != "dirty" {
		t.Fatal("普通退出后应恢复有改动的项目卡片", cards)
	}

	if err := reopened.Logout(); err != nil {
		t.Fatal(err)
	}
	if _, err := reopened.Login(tokenA); err != nil {
		t.Fatal(err)
	}
	if cards := reopened.HomeStatus().Cards; len(cards) != 0 {
		t.Fatal("换人后应清除旧卡片", cards)
	}
	rows, err = reopened.Download(parent, []string{"lab-01"})
	if err != nil || len(rows) != 1 || !rows[0].CanUpdate || rows[0].Path != "" {
		t.Fatal(rows, err)
	}
	if cards := reopened.HomeStatus().Cards; len(cards) != 1 || cards[0].Path != path || cards[0].Local != "dirty" {
		t.Fatal("重选时应打开已有副本并保留本地改动", cards)
	}
	if got := localGit(t, reopened, path, "rev-parse", "HEAD"); got != head {
		t.Fatal("重选时改变了本地提交", got, head)
	}
	data, err := os.ReadFile(filepath.Join(path, "README.md"))
	if err != nil || string(data) != "student's edit" {
		t.Fatal(string(data), err)
	}
	p, err := reopened.PreviewUpload(path, "lab-01")
	if err != nil || p.Create || p.Target != "student1/lab-01" {
		t.Fatal(p, err)
	}
	if err := reopened.UploadConfirmed(path, "lab-01", "update", p); err != nil {
		t.Fatal(err)
	}
	if got := localGit(t, reopened, remote, "show", "main:README.md"); got != "student's edit" {
		t.Fatal(got)
	}
}

func TestDownloadReusesGroupOwnersCardFromPersonalList(t *testing.T) {
	s, _ := recoveryService(t)
	parent := t.TempDir()
	rows, err := s.Download(parent, []string{"lab-01"})
	if err != nil || len(rows) != 1 || rows[0].Path == "" {
		t.Fatal(rows, err)
	}
	path := rows[0].Path
	if _, err := s.GroupConnect("https://gitee.com/student1/lab-01"); err != nil {
		t.Fatal(err)
	}
	rows, err = s.Download(parent, []string{"lab-01"})
	if err != nil || len(rows) != 1 || !rows[0].CanUpdate || rows[0].Reason != "" {
		t.Fatal(rows, err)
	}
	if cards := s.HomeStatus().Cards; len(cards) != 1 || cards[0].Path != path || cards[0].Kind != "group" {
		t.Fatal("同一地址从个人卡片转为小组卡片时应复用原卡片", cards)
	}
	row, err := s.GroupDownload(parent)
	if err != nil || !row.CanUpdate || row.Reason != "" || len(s.HomeStatus().Cards) != 1 {
		t.Fatal(row, err, s.HomeStatus().Cards)
	}
}

func TestOpenLocalProjectUsesOriginAfterMovingFolder(t *testing.T) {
	s, _ := recoveryService(t)
	rows, err := s.Download(t.TempDir(), []string{"lab-01"})
	if err != nil || len(rows) != 1 || rows[0].Path == "" {
		t.Fatal(rows, err)
	}
	path := rows[0].Path
	moved := filepath.Join(filepath.Dir(path), "renamed-copy")
	if err := os.Rename(path, moved); err != nil {
		t.Fatal(err)
	}
	write(t, moved, "README.md", "keep local edit")
	origin := localGit(t, s, moved, "config", "--get", "remote.origin.url")
	localGit(t, s, moved, "remote", "set-url", "origin", remoteBase+"/different-owner/lab-01.git")
	if err := s.OpenLocalProject(moved); err == nil {
		t.Fatal("同名但不同所有者的仓库不应被重新关联")
	}
	if cards := s.HomeStatus().Cards; len(cards) != 1 || cards[0].Path != path || cards[0].Local != "missing" {
		t.Fatal(cards)
	}
	localGit(t, s, moved, "remote", "set-url", "origin", origin)
	if err := s.OpenLocalProject(moved); err != nil {
		t.Fatal(err)
	}
	if cards := s.HomeStatus().Cards; len(cards) != 1 || cards[0].Name != "lab-01" || cards[0].Path != moved || cards[0].Local != "dirty" {
		t.Fatal(cards)
	}
	if data, err := os.ReadFile(filepath.Join(moved, "README.md")); err != nil || string(data) != "keep local edit" {
		t.Fatal(string(data), err)
	}
}

func TestDownloadKeepsAnotherAssociatedCopy(t *testing.T) {
	s, remote := recoveryService(t)
	rows, err := s.Download(t.TempDir(), []string{"lab-01"})
	if err != nil || len(rows) != 1 || rows[0].Path == "" {
		t.Fatal(rows, err)
	}
	current := rows[0].Path
	write(t, current, "README.md", "keep local edit")
	parent, err := canonical(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	other := filepath.Join(parent, "lab-01")
	localGit(t, s, parent, "clone", "--", remote, other)
	rows, err = s.Download(parent, []string{"lab-01"})
	if err != nil || len(rows) != 1 || !rows[0].CanUpdate || rows[0].Reason == "" {
		t.Fatal(rows, err)
	}
	if cards := s.HomeStatus().Cards; len(cards) != 1 || cards[0].Path != current || cards[0].Local != "dirty" {
		t.Fatal("重复下载应保留已关联的副本", cards)
	}
	newRows, err := s.Download(t.TempDir(), []string{"lab-01"})
	if err != nil || len(newRows) != 1 || newRows[0].Path == "" || newRows[0].Reason == "" {
		t.Fatal("允许下载新副本，但保留原关联", newRows, err)
	}
	if cards := s.HomeStatus().Cards; len(cards) != 1 || cards[0].Path != current || cards[0].Local != "dirty" {
		t.Fatal("下载新副本不应替换原关联", cards)
	}
	if err := s.OpenLocalProject(other); err != nil {
		t.Fatal(err)
	}
	if cards := s.HomeStatus().Cards; len(cards) != 1 || cards[0].Path != other {
		t.Fatal("打开本机副本可以明确切换目录", cards)
	}
	localGit(t, s, other, "remote", "set-url", "origin", remoteBase+"/student1/other.git")
	rows, err = s.Download(filepath.Dir(current), []string{"lab-01"})
	if err != nil || len(rows) != 1 || !rows[0].CanUpdate || rows[0].Reason != "" {
		t.Fatal("旧目录改连其他仓库时，应允许恢复原来正确的副本", rows, err)
	}
	if cards := s.HomeStatus().Cards; len(cards) != 1 || cards[0].Path != current || cards[0].Local != "dirty" {
		t.Fatal(cards)
	}
}

func TestDownloadReportsPairingWriteFailure(t *testing.T) {
	s, _ := recoveryService(t)
	parent := t.TempDir()
	rows, err := s.Download(parent, []string{"lab-01"})
	if err != nil || len(rows) != 1 || rows[0].Path == "" {
		t.Fatal(rows, err)
	}
	path := rows[0].Path
	write(t, path, "README.md", "keep local edit")
	// 会话路径是目录，保存时无法将会话文件替换到这里。
	s.store = newSessionStore(t.TempDir())
	rows, err = s.Download(parent, []string{"lab-01"})
	if err != nil || len(rows) != 1 || !rows[0].CanUpdate || !strings.Contains(rows[0].Reason, "写入权限") {
		t.Fatal("应报告已有副本的关联写入失败", rows, err)
	}
	if data, err := os.ReadFile(filepath.Join(path, "README.md")); err != nil || string(data) != "keep local edit" {
		t.Fatal(string(data), err)
	}
}

func TestSameNameFolderDoesNotReplaceExistingRepo(t *testing.T) {
	s, remote := recoveryService(t)
	parent, err := canonical(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(parent, "lab-01")
	if err := os.Mkdir(path, 0700); err != nil {
		t.Fatal(err)
	}
	write(t, path, "README.md", "independent project")
	head := localGit(t, s, remote, "rev-parse", "HEAD")
	if _, err := s.PreviewUpload(path, "lab-01"); err == nil || !strings.Contains(err.Error(), "已有同名仓库") {
		t.Fatal("同名目录不应直接上传到已有提交的仓库", err)
	}
	rows, err := s.Download(parent, []string{"lab-01"})
	if err != nil || len(rows) != 1 || rows[0].CanUpdate || rows[0].Path != "" {
		t.Fatal(rows, err)
	}
	if len(s.HomeStatus().Cards) != 0 {
		t.Fatal("同名目录不应被自动关联")
	}
	if got := localGit(t, s, remote, "rev-parse", "HEAD"); got != head {
		t.Fatal("远程提交意外改变", got, head)
	}
	if data, err := os.ReadFile(filepath.Join(path, "README.md")); err != nil || string(data) != "independent project" {
		t.Fatal(string(data), err)
	}
	if _, err := os.Stat(filepath.Join(path, ".git")); !os.IsNotExist(err) {
		t.Fatal("上传预览不应初始化原目录", err)
	}
}
