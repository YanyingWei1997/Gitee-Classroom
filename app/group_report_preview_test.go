package main

import (
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/xuri/excelize/v2"
)

func TestGroupPreviewExportPinsRosterAndVersion(t *testing.T) {
	base := fakeRemote(t)
	var calls atomic.Int32
	var rosterChanged atomic.Bool
	s := mock(t, func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		switch r.URL.Path {
		case "/repos/lead/team":
			io.WriteString(w, `{"full_name":"lead/team","private":true,"default_branch":"main"}`)
		case "/repos/lead/team/collaborators":
			if rosterChanged.Load() {
				io.WriteString(w, `[{"id":3,"login":"newcomer"}]`)
				return
			}
			io.WriteString(w, `[{"id":2,"login":"member"}]`)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	})
	s.user, s.token = User{Login: "lead", ID: 1}, tokenA
	bare := bareRepo(t, s, base, s.user.Login, "team")
	dir := filepath.Join(t.TempDir(), "team")
	localGit(t, s, filepath.Dir(dir), "clone", "--", bare, dir)
	pairStore(s, PairedRepo{Name: "team", Path: dir, Kind: "group"})
	baseSHA := localGit(t, s, dir, "rev-parse", "HEAD")
	commit := func(u User, message, file string) string {
		if file != "" {
			write(t, dir, file, "data")
			localGit(t, s, dir, "add", "--", file)
		}
		localGit(t, s, dir, append(identArgs(u), "commit", "--allow-empty", "-m", message)...)
		localGit(t, s, dir, "push", "origin", "main")
		return localGit(t, s, dir, "rev-parse", "HEAD")
	}
	shown := commit(User{Login: "member", ID: 2}, "修正图表单位", "图表.txt")
	preview, err := s.PreviewGroupReport(dir, "team", "member\nlead", baseSHA)
	if err != nil || preview.Head != shown || preview.Commits != 1 || preview.Unmatched != 0 || len(preview.Members) != 2 {
		t.Fatalf("preview: %+v, %v", preview, err)
	}
	if member := preview.Members[0]; member.Login != "member" || member.Commits != 1 || member.Status != "发现可归属记录" {
		t.Fatalf("unexpected member summary: %+v", member)
	}
	page, err := s.GroupReportPage(preview.ID, "member", 0)
	if err != nil || page.Total != 1 || len(page.Rows) != 1 || page.Rows[0].Subject != "修正图表单位" || strings.Join(page.Rows[0].Files, "|") != "图表.txt" {
		t.Fatalf("member details: %+v, %v", page, err)
	}
	if page, err := s.GroupReportPage(preview.ID, "lead", 0); err != nil || page.Total != 0 || len(page.Rows) != 0 {
		t.Fatalf("member filter should not return another member's records: %+v, %v", page, err)
	}
	updated := commit(s.user, "预览后组长上传了新版", "")
	rosterChanged.Store(true)
	saveDir := t.TempDir()
	write(t, saveDir, "existing.xlsx", "keep this file")
	existing := filepath.Join(saveDir, "existing.xlsx")
	s.save = func(string) (string, error) { return existing, nil }
	if _, err := s.ExportGroupReportPreview(preview.ID); err == nil {
		t.Fatal("saving over an existing file must fail")
	}
	if data, err := os.ReadFile(existing); err != nil || string(data) != "keep this file" {
		t.Fatalf("existing file changed: %q, %v", data, err)
	}
	s.save = func(string) (string, error) { return filepath.Join(saveDir, "pinned.xlsx"), nil }
	exported, err := s.ExportGroupReportPreview(preview.ID)
	if err != nil || exported.Head != shown || exported.Commits != 1 || calls.Load() != 2 {
		t.Fatalf("export must use exactly the preview snapshot and roster: %+v, %v, API calls %d", exported, err, calls.Load())
	}
	f, err := excelize.OpenFile(exported.Path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	assertCell(t, f, memberSheet, "B4", shown)
	assertCell(t, f, memberSheet, "A12", "member")
	assertCell(t, f, commitSheet, "F2", "修正图表单位")
	assertCell(t, f, commitSheet, "F3", "")
	newPreview, err := s.PreviewGroupReport(dir, "team", "", baseSHA)
	if err != nil || newPreview.Head != updated || newPreview.Commits != 2 || newPreview.Unmatched != 1 {
		t.Fatalf("fresh preview should reflect latest shared version and roster: %+v, %v", newPreview, err)
	}
	if _, err := s.GroupReportPage(preview.ID, "", 0); err == nil {
		t.Fatal("replaced preview should not remain accessible")
	}
	if page, err := s.GroupReportPage(newPreview.ID, "!unmatched", 0); err != nil || page.Total != 1 || page.Rows[0].ID != shown {
		t.Fatalf("unmatched member filter: %+v, %v", page, err)
	}
	if err := s.Logout(); err != nil {
		t.Fatal(err)
	}
	if _, err := s.GroupReportPage(newPreview.ID, "", 0); err == nil {
		t.Fatal("signed-out user must not read cached member data")
	}
}

func TestGroupReportPageLimit(t *testing.T) {
	s := newService()
	s.user, s.token = User{Login: "lead", ID: 1}, tokenA
	commits := make([]reportCommit, groupContributionPageSize+1)
	commits[0].Subject = "fixture-" + tokenA
	s.reportPreview = &cachedGroupReport{id: "fixture", owner: s.user, report: groupReport{Commits: commits}}
	page, err := s.GroupReportPage("fixture", "", 0)
	if err != nil || len(page.Rows) != groupContributionPageSize || page.Total != len(commits) || strings.Contains(page.Rows[0].Subject, tokenA) {
		t.Fatalf("paged preview: %+v, %v", page, err)
	}
	page, err = s.GroupReportPage("fixture", "", groupContributionPageSize)
	if err != nil || len(page.Rows) != 1 || page.Total != len(commits) {
		t.Fatalf("last page: %+v, %v", page, err)
	}
}
