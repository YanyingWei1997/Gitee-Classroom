package main

import (
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestGroupLinkValidation(t *testing.T) {
	for _, bad := range []string{"http://gitee.com/a/b", "https://gitee.com.evil.local/a/b", "https://u@gitee.com/a/b", "https://gitee.com/a/b?token=x", "https://gitee.com/a/b/team", "https://gitee.com/a/%62", "https://gitee.com/a/b#x", "https://gitee.com:443/a/b", "https://gitee.com/a/../b"} {
		if _, err := groupFromLink(bad); err == nil {
			t.Fatal("accepted", bad)
		}
	}
	if name, err := groupFromLink(" https://gitee.com/student-lead/work-7.git "); err != nil || name != "student-lead/work-7" {
		t.Fatal(name, err)
	}
}

func TestGroupScopeUsesOwnTokenAndDoesNotOverwrite(t *testing.T) {
	s := mock(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+tokenA {
			t.Error("wrong credentials")
		}
		switch r.URL.Path {
		case "/repos/lead/teamwork":
			io.WriteString(w, `{"full_name":"lead/teamwork","private":true,"default_branch":"main"}`)
		case "/repos/lead/public":
			io.WriteString(w, `{"full_name":"lead/public","private":false,"default_branch":"main"}`)
		default:
			w.WriteHeader(404)
		}
	})
	s.user, s.token = User{Login: "student1", ID: 9}, tokenA
	if group, err := s.GroupConnect("https://gitee.com/lead/public"); err != nil || group.Owner {
		t.Fatal(group, err)
	}
	if _, err := s.GroupConnect("https://gitee.com/lead/noaccess"); err == nil {
		t.Fatal("connected inaccessible repo")
	}
	group, err := s.GroupConnect("https://gitee.com/lead/teamwork")
	if err != nil || group.Owner || group.URL != "https://gitee.com/lead/teamwork" {
		t.Fatal(group, err)
	}
	var copied string
	s.copy = func(p string) bool { copied = p; return true }
	if err = s.GroupCopyLink(); err != nil || copied != group.URL {
		t.Fatal(copied, err)
	}
	if err = s.GroupInvitePage(); err == nil {
		t.Fatal("invitation button allowed for member")
	}
	parent, err := canonical(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(parent, "teamwork")
	if err = os.Mkdir(p, 0700); err != nil {
		t.Fatal(err)
	}
	localGit(t, s, p, "init", "-b", "draft")
	localGit(t, s, p, "remote", "add", "origin", group.URL+".git")
	write(t, p, "作业.py", "print('keep')")
	info, err := s.FolderInfo(p)
	if err != nil || info.Kind != "paired" || info.Remote != "lead/teamwork" {
		t.Fatal(info, err)
	}
	upload, err := s.PreviewUpload(p, "teamwork")
	if err != nil || upload.Create || upload.Target != "lead/teamwork" {
		t.Fatal(upload, err)
	}
	if err = s.UploadConfirmed(p, "teamwork", "demo", upload); err == nil || !strings.Contains(err.Error(), "默认分支") {
		t.Fatal(err)
	}
	row, err := s.GroupDownload(parent)
	if err != nil || !row.CanUpdate || row.Destination != p || row.Path != "" {
		t.Fatal(row, err)
	}
	if err = s.Logout(); err != nil || s.State().Group.Full != "" {
		t.Fatal(err)
	}
	info, err = s.FolderInfo(p)
	if err != nil || info.Kind != "unlinked" {
		t.Fatal(info, err)
	}
}

func TestGroupCreateAndOfficialPages(t *testing.T) {
	s := mock(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method == "POST" && r.URL.Path == "/user/repos" {
			_ = r.ParseForm()
			if r.Form.Get("private") != "true" || r.Form.Get("auto_init") != "true" || r.Form.Get("name") != "small-group" {
				t.Error("wrong creation options")
			}
			io.WriteString(w, `{"full_name":"student1/small-group","private":true,"default_branch":"main"}`)
			return
		}
		w.WriteHeader(404)
	})
	s.user, s.token = User{Login: "student1"}, tokenA
	group, err := s.GroupCreateWithVisibility("small-group", "private")
	if err != nil || !group.Owner {
		t.Fatal(group, err)
	}
	var opened string
	s.open = func(link string) error { opened = link; return nil }
	if err = s.GroupInvitePage(); err != nil || opened != "https://gitee.com/student1/small-group/team" {
		t.Fatal(opened, err)
	}
	if err = s.OpenTokenPage(); err != nil || opened != "https://gitee.com/profile/personal_access_tokens" {
		t.Fatal(opened, err)
	}
}
