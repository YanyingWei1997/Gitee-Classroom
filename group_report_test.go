package main

import (
	"bytes"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/xuri/excelize/v2"
)

func TestExportGroupReportSharedSnapshot(t *testing.T) {
	const project, full = "team-report", "lead/team-report"
	base := fakeRemote(t)
	var requests atomic.Int32
	s := mock(t, func(w http.ResponseWriter, req *http.Request) {
		requests.Add(1)
		if req.Method != http.MethodGet || req.Header.Get("Authorization") != "Bearer "+tokenA || strings.Contains(req.URL.String(), tokenA) {
			t.Error("unexpected report request")
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		switch req.URL.Path {
		case "/repos/" + full:
			io.WriteString(w, `{"full_name":"lead/team-report","private":true,"default_branch":"main"}`)
		case "/repos/" + full + "/collaborators":
			io.WriteString(w, `[{"login":"member","id":2},{"login":"quiet","id":3}]`)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	})
	s.user, s.token = User{Login: "lead", ID: 1}, tokenA
	bare := bareRepo(t, s, base, "lead", project)
	seed := localGit(t, s, bare, "rev-parse", "main")
	ownerPair := filepath.Join(t.TempDir(), "owner copy")
	builder := filepath.Join(t.TempDir(), "publisher copy")
	for _, clone := range []string{ownerPair, builder} {
		localGit(t, s, filepath.Dir(clone), "clone", bare, clone)
	}
	pairStore(s, PairedRepo{Name: project, Kind: "group", Path: ownerPair})
	if cards := s.HomeStatus().Cards; len(cards) != 1 || !cards[0].CanExport {
		t.Fatalf("group owner card should show export: %+v", cards)
	}
	const chinese = "分析 结果.txt"
	localGit(t, s, builder, "checkout", "-b", "side")
	write(t, builder, chinese, "model")
	localGit(t, s, builder, "add", "--", chinese)
	localGit(t, s, builder, append(identArgs(User{Login: "old-member", ID: 2}), "commit", "-m", "=1+1")...)
	memberSHA := localGit(t, s, builder, "rev-parse", "HEAD")
	localGit(t, s, builder, "checkout", "main")
	localGit(t, s, builder, "-c", "user.name=member", "-c", "user.email=example@elsewhere.invalid", "commit", "--allow-empty", "-m", "同名待核对")
	localGit(t, s, builder, append(identArgs(s.user), "merge", "--no-ff", "-m", "整合分析", "side")...)
	localGit(t, s, builder, append(identArgs(s.user), "commit", "--amend", "--no-edit", "--author=Unrelated Author <other@example.invalid>")...)
	head := localGit(t, s, builder, "rev-parse", "HEAD")
	localGit(t, s, builder, "push", "origin", "main")
	localGit(t, s, builder, "checkout", "side")
	localGit(t, s, builder, append(identArgs(s.user), "commit", "--allow-empty", "-m", "不在默认分支")...)
	unmerged := localGit(t, s, builder, "rev-parse", "HEAD")
	localGit(t, s, builder, "push", "origin", "side:refs/heads/unmerged")
	localGit(t, s, ownerPair, append(identArgs(s.user), "commit", "--allow-empty", "-m", "本机未上传")...)
	localHEAD := localGit(t, s, ownerPair, "rev-parse", "HEAD")
	write(t, ownerPair, "local.txt", "local uncommitted")

	output := filepath.Join(t.TempDir(), "小组贡献记录")
	s.save = func(string) (string, error) { return output, nil }
	result, err := s.ExportGroupReport(ownerPair, project, "member\nquiet\nlead\nclassmate\nMEMBER", seed)
	if err != nil || result.Path != output+".xlsx" || result.Branch != "main" || result.Head != head || result.Commits != 3 {
		t.Fatalf("export: %+v %v", result, err)
	}
	if n := requests.Load(); n != 2 {
		t.Fatalf("expected only two read-only API requests, got %d", n)
	}
	if got := localGit(t, s, ownerPair, "rev-parse", "HEAD"); got != localHEAD {
		t.Fatalf("export updated local HEAD: %s", got)
	}
	if _, err := os.Stat(filepath.Join(ownerPair, ".git", "FETCH_HEAD")); !os.IsNotExist(err) {
		t.Fatalf("export should not fetch into the project: %v", err)
	}
	if got := localGit(t, s, ownerPair, "status", "--porcelain"); got != "?? local.txt" {
		t.Fatalf("export changed local edits: %q", got)
	}
	f, err := excelize.OpenFile(result.Path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if !reflect.DeepEqual(f.GetSheetList(), []string{memberSheet, commitSheet}) {
		t.Fatal(f.GetSheetList())
	}
	assertCell(t, f, memberSheet, "B4", head)
	assertCell(t, f, memberSheet, "B5", seed)
	assertCell(t, f, memberSheet, "A12", "member")
	assertCell(t, f, memberSheet, "B12", "1")
	assertCell(t, f, memberSheet, "D12", "1")
	assertCell(t, f, memberSheet, "A13", "quiet")
	assertCell(t, f, memberSheet, "E13", "未找到可归属记录")
	assertCell(t, f, memberSheet, "A14", "lead")
	assertCell(t, f, memberSheet, "B14", "0")
	assertCell(t, f, memberSheet, "C14", "1")
	assertCell(t, f, memberSheet, "A15", "classmate")
	assertCell(t, f, commitSheet, "A2", "合并者")
	assertCell(t, f, commitSheet, "B2", "lead")
	assertCell(t, f, commitSheet, "H2", chinese)
	rows, err := f.GetRows(commitSheet)
	if err != nil || len(rows) != 4 {
		t.Fatalf("workbook should contain only the three shared commits: %v %v", rows, err)
	}
	for i, row := range rows[2:] {
		if row[8] != memberSHA {
			continue
		}
		cell := fmt.Sprintf("I%d", i+3)
		ok, link, err := f.GetCellHyperLink(commitSheet, cell)
		if err != nil || !ok || link != "https://gitee.com/"+full+"/commit/"+memberSHA {
			t.Fatalf("bad commit link: %v %s %v", ok, link, err)
		}
		assertCell(t, f, commitSheet, fmt.Sprintf("F%d", i+3), "=1+1")
		formula, _ := f.GetCellFormula(commitSheet, fmt.Sprintf("F%d", i+3))
		if formula != "" {
			t.Fatalf("untrusted commit message stored as a formula: %s", formula)
		}
		break
	}
	if _, err := s.ExportGroupReport(ownerPair, project, "", seed); err == nil || !strings.Contains(err.Error(), "同名文件") || requests.Load() != 2 {
		t.Fatalf("should refuse an existing file before network activity: %v", err)
	}
	s.save = func(string) (string, error) { return filepath.Join(ownerPair, "private.xlsx"), nil }
	if _, err := s.ExportGroupReport(ownerPair, project, "", seed); err == nil || !strings.Contains(err.Error(), "项目文件夹外") || requests.Load() != 2 {
		t.Fatalf("should refuse to save personal records in a project: %v", err)
	}
	s.save = func(string) (string, error) { return "", nil }
	if cancelled, err := s.ExportGroupReport(ownerPair, project, "", seed); err != nil || cancelled.Path != "" || requests.Load() != 2 {
		t.Fatalf("cancelled export: %+v %v", cancelled, err)
	}
	badPath := output + "-invalid-baseline.xlsx"
	s.save = func(string) (string, error) { return badPath, nil }
	if _, err := s.ExportGroupReport(ownerPair, project, "", unmerged); err == nil || !strings.Contains(err.Error(), "起始版本不在") {
		t.Fatalf("baseline on a different branch should be rejected: %v", err)
	}
	if _, err := os.Stat(badPath); !os.IsNotExist(err) {
		t.Fatalf("failed baseline export left a file: %v", err)
	}
}

func TestGroupReportPermissions(t *testing.T) {
	base := fakeRemote(t)
	s := newService()
	s.store = newSessionStore(filepath.Join(t.TempDir(), "session.json"))
	s.user, s.token = User{Login: "member", ID: 2}, tokenA
	s.save = func(string) (string, error) {
		t.Fatal("must not open the save dialog without permission")
		return "", nil
	}
	remote := bareRepo(t, s, base, "lead", "team")
	dir := filepath.Join(t.TempDir(), "member clone")
	localGit(t, s, filepath.Dir(dir), "clone", remote, dir)
	pairStore(s, PairedRepo{Name: "team", Kind: "group", Path: dir})
	if s.HomeStatus().Cards[0].CanExport {
		t.Fatal("member card should not show export")
	}
	if _, err := s.ExportGroupReport(dir, "team", "", ""); err == nil || !strings.Contains(err.Error(), "只有仓库所有者") {
		t.Fatalf("non-owner export was not refused: %v", err)
	}
	s.user = User{Login: "lead", ID: 1}
	pairStore(s, PairedRepo{Name: "team", Kind: "personal", Path: dir})
	if s.HomeStatus().Cards[0].CanExport {
		t.Fatal("personal card should not show export")
	}
	if _, err := s.ExportGroupReport(dir, "team", "", ""); err == nil || !strings.Contains(err.Error(), "只有仓库所有者") {
		t.Fatalf("personal card export was not refused: %v", err)
	}
}

func TestGroupReportMemberPagination(t *testing.T) {
	s := mock(t, func(w http.ResponseWriter, req *http.Request) {
		switch req.URL.Query().Get("page") {
		case "1":
			fmt.Fprint(w, "[")
			for i := 0; i < 100; i++ {
				if i != 0 {
					fmt.Fprint(w, ",")
				}
				fmt.Fprintf(w, `{"login":"user-%03d","id":%d}`, i, i+2)
			}
			fmt.Fprint(w, "]")
		case "2":
			fmt.Fprint(w, `[{"login":"last-member","id":102}]`)
		default:
			w.WriteHeader(http.StatusBadRequest)
		}
	})
	members, source, err := s.reportMembers(User{Login: "lead", ID: 1}, tokenA, "lead/team", nil)
	if err != nil || len(members) != 102 || members[0].Login != "last-member" || !strings.Contains(source, "仓库成员") {
		t.Fatalf("did not read all member pages: %d %q %v", len(members), source, err)
	}
}

func TestGroupReportMemberPaginationLimit(t *testing.T) {
	var extra atomic.Bool
	s := mock(t, func(w http.ResponseWriter, req *http.Request) {
		page, _ := strconv.Atoi(req.URL.Query().Get("page"))
		switch {
		case page >= 1 && page <= 10:
			members := make([]string, 100)
			for i := range members {
				id := (page-1)*100 + i + 2
				members[i] = fmt.Sprintf(`{"login":"member-%d","id":%d}`, id, id)
			}
			fmt.Fprint(w, "["+strings.Join(members, ",")+"]")
		case page == 11 && extra.Load():
			fmt.Fprint(w, `[{"login":"extra","id":1002}]`)
		case page == 11:
			fmt.Fprint(w, `[]`)
		default:
			w.WriteHeader(http.StatusBadRequest)
		}
	})
	owner := User{Login: "lead", ID: 1}
	members, _, err := s.reportMembers(owner, tokenA, "lead/team", nil)
	if err != nil || len(members) != 1001 {
		t.Fatalf("exact pagination limit should succeed, got %d: %v", len(members), err)
	}
	extra.Store(true)
	if _, _, err := s.reportMembers(owner, tokenA, "lead/team", nil); err == nil || !strings.Contains(err.Error(), "仓库成员过多") {
		t.Fatalf("oversized roster must not be truncated: %v", err)
	}
}

func TestWorkbookTextAndEmptyRange(t *testing.T) {
	token := "fixture-credential-export"
	var buf bytes.Buffer
	report := groupReport{Members: []reportMember{{User: User{Login: "alice", ID: 1}}}, RosterSource: "测试\x01" + token}
	if err := writeGroupWorkbook(&buf, report, token); err != nil {
		t.Fatal(err)
	}
	f, err := excelize.OpenReader(&buf)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	assertCell(t, f, memberSheet, "B7", "测试�[已隐藏]")
	assertCell(t, f, memberSheet, "E12", "未找到可归属记录")
	if rows, err := f.GetRows(commitSheet); err != nil || len(rows) != 1 {
		t.Fatalf("empty range should still have a header: %v %v", rows, err)
	}
}

func assertCell(t *testing.T, f *excelize.File, sheet, cell, want string) {
	t.Helper()
	got, err := f.GetCellValue(sheet, cell)
	if err != nil || got != want {
		t.Errorf("%s!%s = %q, want %q (%v)", sheet, cell, got, want, err)
	}
}
