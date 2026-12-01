package main

import (
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
)

func TestCreateAndUploadWithVisibility(t *testing.T) {
	for _, test := range []struct {
		visibility string
		private    string
	}{
		{"private", "true"},
		{"public", "false"},
	} {
		t.Run(test.visibility, func(t *testing.T) {
			base := fakeRemote(t)
			var created atomic.Bool
			s := mock(t, func(w http.ResponseWriter, r *http.Request) {
				switch {
				case r.Method == "POST" && r.URL.Path == "/user/repos":
					if err := r.ParseForm(); err != nil || r.Form.Get("private") != test.private || r.Form.Get("auto_init") != "false" {
						t.Errorf("unexpected creation options: %v", r.Form)
					}
					created.Store(true)
				case r.Method == "GET" && r.URL.Path == "/repos/student1/lesson" && created.Load():
				default:
					w.WriteHeader(http.StatusNotFound)
					return
				}
				fmt.Fprintf(w, `{"full_name":"student1/lesson","private":%s,"empty":true,"default_branch":"main"}`, test.private)
			})
			s.user, s.token = User{Login: "student1", ID: 1}, tokenA
			emptyBare(t, s, base, "student1", "lesson")
			dir := t.TempDir()
			write(t, dir, "answer.txt", "first version")
			preview, err := s.PreviewUpload(dir, "lesson")
			if err != nil || !preview.Create || preview.Visibility != "private" {
				t.Fatal(preview, err)
			}
			preview.Visibility = test.visibility
			if err = s.UploadConfirmed(dir, "lesson", "", preview); err != nil {
				t.Fatal(err)
			}
			remote := filepath.Join(base, "student1", "lesson.git")
			if got := localGit(t, s, remote, "show", "main:answer.txt"); got != "first version" {
				t.Fatal(got)
			}
		})
	}
}

func TestDownloadAndUpdateExistingPublicRepo(t *testing.T) {
	base := fakeRemote(t)
	s := mock(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/repos/student1/lesson" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		io.WriteString(w, `{"full_name":"student1/lesson","private":false,"default_branch":"main"}`)
	})
	s.user, s.token = User{Login: "student1", ID: 1}, tokenA
	remote := bareRepo(t, s, base, "student1", "lesson")
	rows, err := s.Download(t.TempDir(), []string{"lesson"})
	if err != nil || len(rows) != 1 || rows[0].Path == "" {
		t.Fatal(rows, err)
	}
	dir := rows[0].Path
	write(t, dir, "answer.txt", "next version")
	preview, err := s.PreviewUpload(dir, "lesson")
	if err != nil || preview.Create || preview.Visibility != "public" {
		t.Fatal(preview, err)
	}
	unconfirmed := preview
	unconfirmed.Visibility = ""
	if err = s.UploadConfirmed(dir, "lesson", "", unconfirmed); err == nil {
		t.Fatal("上传调用未确认公有可见性却成功了")
	}
	if err = s.UploadConfirmed(dir, "lesson", "", preview); err != nil {
		t.Fatal(err)
	}
	if got := localGit(t, s, remote, "show", "main:answer.txt"); got != "next version" {
		t.Fatal(got)
	}
}

func TestUploadStopsIfVisibilityChanges(t *testing.T) {
	for _, test := range []struct {
		name          string
		privateReads  int32
		localRepoMade bool
	}{
		{"在确认后变更", 1, false},
		{"在推送前变更", 2, true},
	} {
		t.Run(test.name, func(t *testing.T) {
			base := fakeRemote(t)
			var reads atomic.Int32
			s := mock(t, func(w http.ResponseWriter, r *http.Request) {
				fmt.Fprintf(w, `{"full_name":"student1/lesson","private":%t,"empty":true,"default_branch":"main"}`, reads.Add(1) <= test.privateReads)
			})
			s.user, s.token = User{Login: "student1", ID: 1}, tokenA
			emptyBare(t, s, base, "student1", "lesson")
			dir := t.TempDir()
			write(t, dir, "answer.txt", "keep private")
			preview, err := s.PreviewUpload(dir, "lesson")
			if err != nil || preview.Create || preview.Visibility != "private" {
				t.Fatal(preview, err)
			}
			if err = s.UploadConfirmed(dir, "lesson", "", preview); err == nil || !strings.Contains(err.Error(), "可见性") {
				t.Fatal(err)
			}
			_, err = os.Stat(filepath.Join(dir, ".git"))
			if test.localRepoMade && err != nil || !test.localRepoMade && !os.IsNotExist(err) {
				t.Fatalf("意外的本地仓库状态：%v", err)
			}
			remote := filepath.Join(base, "student1", "lesson.git")
			if got := localGit(t, s, remote, "for-each-ref", "refs/heads/"); got != "" {
				t.Fatalf("远端产生了提交：%s", got)
			}
		})
	}
}
