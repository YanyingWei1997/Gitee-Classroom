package main

import (
	"fmt"
	"net/http"
	"testing"
)

func TestStandalonePublicRepoCreation(t *testing.T) {
	for _, test := range []struct {
		name     string
		autoInit string
		create   func(*Service) error
	}{
		{"empty", "false", func(s *Service) error {
			return s.CreateEmptyWithVisibility("project", "public")
		}},
		{"group", "true", func(s *Service) error {
			_, err := s.GroupCreateWithVisibility("project", "public")
			return err
		}},
	} {
		t.Run(test.name, func(t *testing.T) {
			s := mock(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != "POST" || r.URL.Path != "/user/repos" {
					w.WriteHeader(http.StatusNotFound)
					return
				}
				if err := r.ParseForm(); err != nil || r.Form.Get("private") != "false" || r.Form.Get("auto_init") != test.autoInit {
					t.Errorf("创建请求参数不正确：%v", r.Form)
				}
				fmt.Fprint(w, `{"full_name":"student1/project","private":false}`)
			})
			s.user, s.token = User{Login: "student1", ID: 1}, tokenA
			if err := test.create(s); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestInvalidVisibilityDoesNotContactGitee(t *testing.T) {
	s := mock(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("无效可见性不应发出请求：%s %s", r.Method, r.URL.Path)
		w.WriteHeader(http.StatusNotFound)
	})
	s.user, s.token = User{Login: "student1", ID: 1}, tokenA
	if err := s.CreateEmptyWithVisibility("project", "internal"); err == nil {
		t.Error("新建空仓库接受了无效可见性")
	}
	if _, err := s.GroupCreateWithVisibility("project", ""); err == nil {
		t.Error("新建小组仓库接受了空可见性")
	}
}
