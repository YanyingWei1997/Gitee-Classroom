package main

import (
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
)

func TestGroupWorkflow(t *testing.T) {
	const name = "team-data"
	const full = "lead/" + name
	const link = "https://gitee.com/" + full
	const memberCredential = "workflow-member-fixture"
	base := fakeRemote(t)
	var created, invited atomic.Bool
	lead := mock(t, func(w http.ResponseWriter, r *http.Request) {
		credential := r.Header.Get("Authorization")
		const repo = `{"full_name":"lead/team-data","private":true,"default_branch":"main"}`
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/user/repos":
			if err := r.ParseForm(); err != nil || credential != "Bearer "+tokenA ||
				r.Form.Get("name") != name || r.Form.Get("private") != "true" || r.Form.Get("auto_init") != "true" {
				t.Error("unexpected group creation request")
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			created.Store(true)
			w.WriteHeader(http.StatusCreated)
			io.WriteString(w, repo)
		case r.Method == http.MethodGet && r.URL.Path == "/repos/"+full && created.Load():
			if credential == "Bearer "+tokenA || (credential == "Bearer "+memberCredential && invited.Load()) {
				io.WriteString(w, repo)
				return
			}
			w.WriteHeader(http.StatusNotFound)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	})
	lead.user, lead.token = User{Login: "lead", ID: 1}, tokenA
	member := newService()
	member.base = lead.base
	member.store = newSessionStore(filepath.Join(t.TempDir(), "session.json"))
	member.user, member.token = User{Login: "member", ID: 2}, memberCredential
	bare := bareRepo(t, lead, base, "lead", name)

	group, err := lead.GroupCreateWithVisibility(name, "private")
	if err != nil || !group.Owner || group.Full != full {
		t.Fatalf("create: %+v, %v", group, err)
	}
	if _, err := member.GroupConnect(link); err == nil {
		t.Fatal("private group was accessible before invitation")
	}
	var opened, copied string
	lead.open = func(url string) error { opened = url; return nil }
	lead.copy = func(url string) bool { copied = url; return true }
	if err := lead.GroupInvitePage(); err != nil || opened != link+"/team" {
		t.Fatalf("open invitation page: %q, %v", opened, err)
	}
	invited.Store(true)
	if err := lead.GroupCopyLink(); err != nil || copied != link {
		t.Fatalf("copy group link: %q, %v", copied, err)
	}
	if joined, err := member.GroupConnect(copied); err != nil || joined.Owner || joined.Full != full {
		t.Fatalf("join: %+v, %v", joined, err)
	}
	if err := member.GroupInvitePage(); err == nil {
		t.Fatal("member could open the owner invitation action")
	}
	leadDir := groupDownloadForTest(t, lead)
	memberDir := groupDownloadForTest(t, member)
	assertContent := func(dir, file, want string) {
		t.Helper()
		got, err := os.ReadFile(filepath.Join(dir, file))
		if err != nil || string(got) != want {
			t.Fatalf("%s: got %q, want %q, error %v", file, got, want, err)
		}
	}
	assertContent(leadDir, "README.md", "seed")
	assertContent(memberDir, "README.md", "seed")

	const shared = "科研报告 草稿.txt"
	write(t, leadDir, shared, "共同版本\n")
	groupUploadForTest(t, lead, leadDir, name, full)
	if cards := lead.HomeStatus().Cards; len(cards) != 1 || cards[0].Kind != "group" || cards[0].LastUpload == "" {
		t.Errorf("group owner upload should update the one group card: %+v", cards)
	}
	if pulled := member.PullV2(memberDir); pulled.State != "pulled" {
		t.Fatalf("member update: %+v", pulled)
	}
	assertContent(memberDir, shared, "共同版本\n")

	write(t, memberDir, "member.txt", "member contribution\n")
	groupUploadForTest(t, member, memberDir, name, full)
	write(t, leadDir, "lead.txt", "lead contribution\n")
	preview, err := lead.PreviewUpload(leadDir, name)
	if err != nil {
		t.Fatal(err)
	}
	before := localGit(t, lead, leadDir, "rev-parse", "HEAD")
	if err := lead.UploadConfirmed(leadDir, name, "upload from outdated copy", preview); err == nil ||
		!strings.Contains(err.Error(), "仅保存到本机") || !strings.Contains(err.Error(), "下载最新版本") {
		t.Fatalf("outdated copy should be blocked with recovery instructions: %v", err)
	}
	if pulled := lead.PullV2(leadDir); pulled.State != "blocked" || !strings.Contains(pulled.Message, "仅保存到本机") {
		t.Fatalf("dirty working copy should be blocked with recovery instructions: %+v", pulled)
	}
	if head := localGit(t, lead, leadDir, "rev-parse", "HEAD"); head != before {
		t.Fatal("blocked upload changed local HEAD")
	}
	assertContent(leadDir, "lead.txt", "lead contribution\n")
	const leadNote = "补充组长的分析结果"
	files, err := lead.PreviewSave(leadDir)
	if err != nil || len(files) != 1 {
		t.Fatalf("preview local note: %v %v", files, err)
	}
	if err := lead.SaveLocal(leadDir, leadNote, files); err != nil {
		t.Fatal(err)
	}
	if got := lead.CheckRemote()["group/"+name]; got != "diverged" {
		t.Fatalf("group owner has both local-only and remote-only commits: %q", got)
	}
	if pulled := lead.PullV2(leadDir); pulled.State != "merged" {
		t.Fatalf("clean merge: %+v", pulled)
	}
	if got := lead.CheckRemote()["group/"+name]; got != "ahead" {
		t.Fatalf("merge saved locally must remain marked as not uploaded: %q", got)
	}
	groupUploadForTest(t, lead, leadDir, name, full)
	if got := lead.CheckRemote()["group/"+name]; got != "uptodate" {
		t.Fatalf("upload should be verified in the shared branch: %q", got)
	}
	if got := localGit(t, lead, bare, "log", "-1", "--format=%s", "main", "--", "lead.txt"); got != leadNote {
		t.Fatalf("saved note was lost during merge and upload: %q", got)
	}
	if pulled := member.PullV2(memberDir); pulled.State != "pulled" {
		t.Fatalf("update after clean merge: %+v", pulled)
	}
	assertContent(memberDir, "lead.txt", "lead contribution\n")
	assertContent(memberDir, "member.txt", "member contribution\n")

	write(t, leadDir, shared, "组长的改动\n")
	write(t, memberDir, shared, "组员的改动\n")
	groupSaveForTest(t, member, memberDir)
	groupUploadForTest(t, lead, leadDir, name, full)
	for _, attempt := range []string{"start", "resume"} {
		pulled := member.PullV2(memberDir)
		if pulled.State != "conflict" || len(pulled.Conflicts) != 1 || pulled.Conflicts[0] != shared {
			t.Fatalf("%s Unicode conflict: %+v", attempt, pulled)
		}
	}
	if err := member.ResolveConflict(memberDir, shared, "both"); err != nil {
		t.Fatal(err)
	}
	if err := member.FinishMerge(memberDir); err != nil {
		t.Fatal(err)
	}
	groupUploadForTest(t, member, memberDir, name, full)
	if pulled := lead.PullV2(leadDir); pulled.State != "pulled" {
		t.Fatalf("leader update after conflict: %+v", pulled)
	}
	const merged = "组员的改动\n组长的改动\n"
	assertContent(leadDir, shared, merged)
	assertContent(memberDir, shared, merged)
	if got := localGit(t, lead, bare, "show", "main:"+shared); got != strings.TrimSpace(merged) {
		t.Fatalf("remote did not retain both contributions: %q", got)
	}
	history, err := lead.History(leadDir)
	if err != nil {
		t.Fatal(err)
	}
	for _, label := range []string{"提交作者 · lead", "提交作者 · member", "提交作者 · Seed", "合并者 · lead", "合并者 · member"} {
		if !strings.Contains(history, label) {
			t.Errorf("history is missing %q: %s", label, history)
		}
	}
	if strings.Contains(history, "@users.noreply.invalid") {
		t.Error("history should not display commit email addresses")
	}

	// 换人后保留在磁盘上的同一仓库应能重新添加到首页。
	member.store = newSessionStore(filepath.Join(t.TempDir(), "session.json"))
	if _, err := member.GroupConnect(link); err != nil {
		t.Fatal(err)
	}
	if row, err := member.GroupDownload(filepath.Dir(memberDir)); err != nil || !row.CanUpdate || row.Destination != memberDir {
		t.Fatalf("reuse existing clone: %+v, %v", row, err)
	}
	if cards := member.HomeStatus().Cards; len(cards) != 1 || cards[0].Kind != "group" || cards[0].Path != memberDir {
		t.Fatalf("existing clone was not restored to the group card: %+v", cards)
	}
	assertContent(memberDir, shared, merged)

	// Git 拒绝写入时，远端分支和上传状态保持原样，本地提交仍可继续使用。
	localGit(t, lead, bare, "config", "receive.hideRefs", "refs/heads/main")
	write(t, memberDir, "local-only.txt", "keep this edit\n")
	preview, err = member.PreviewUpload(memberDir, name)
	if err != nil || preview.Target != full {
		t.Fatalf("read-only preview: %+v, %v", preview, err)
	}
	remoteHead := localGit(t, lead, bare, "rev-parse", "main")
	if err := member.UploadConfirmed(memberDir, name, "preserve this local commit", preview); err == nil {
		t.Fatal("the Git remote should reject this write")
	}
	if got := localGit(t, lead, bare, "rev-parse", "main"); got != remoteHead {
		t.Fatalf("failed upload advanced the remote: %s", got)
	}
	if got := localGit(t, member, memberDir, "show", "HEAD:local-only.txt"); got != "keep this edit" {
		t.Fatalf("failed upload did not retain the local commit: %q", got)
	}
	if cards := member.HomeStatus().Cards; len(cards) != 1 || cards[0].LastUpload != "" {
		t.Fatalf("failed upload should not update card status: %+v", cards)
	}
}

func groupDownloadForTest(t *testing.T, service *Service) string {
	t.Helper()
	row, err := service.GroupDownload(t.TempDir())
	if err != nil || row.Path == "" {
		t.Fatalf("download: %+v, %v", row, err)
	}
	return row.Path
}

func groupUploadForTest(t *testing.T, service *Service, dir, name, target string) {
	t.Helper()
	preview, err := service.PreviewUpload(dir, name)
	if err != nil || preview.Create || preview.Target != target || preview.Visibility != "private" {
		t.Fatalf("upload preview: %+v, %v", preview, err)
	}
	if err := service.UploadConfirmed(dir, name, "team sync", preview); err != nil {
		t.Fatalf("upload: %v", err)
	}
}

func groupSaveForTest(t *testing.T, service *Service, dir string) {
	t.Helper()
	files, err := service.PreviewSave(dir)
	if err != nil || len(files) == 0 {
		t.Fatalf("save preview: %q, %v", files, err)
	}
	if err := service.SaveLocal(dir, "local changes", files); err != nil {
		t.Fatal(err)
	}
}
