package main

import (
	"os"
	"path/filepath"
	"time"
)

// CardView 是首页上一张仓库卡片要显示的全部内容。
type CardView struct {
	Name       string `json:"name"`
	Kind       string `json:"kind"` // "personal" | "group"
	Path       string `json:"path"`
	LastUpload string `json:"last_upload"`
	Local      string `json:"local"` // "clean" | "dirty" | "merging" | "missing" | "notgit"
	CanExport  bool   `json:"can_export"`
}

type HomeView struct {
	User    string     `json:"user"`
	Offline bool       `json:"offline"`
	Cards   []CardView `json:"cards"`
}

// registerPairing 在上传/下载成功后登记或更新一个已取回仓库；按仓库名去重。
func (s *Service) registerPairing(path, name, kind string, uploaded bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	st := s.store.Load()
	st.Token, st.User, st.Group = s.token, s.user, s.group
	for i := range st.Repos {
		if st.Repos[i].Name == name && st.Repos[i].Kind == kind { // 个人与小组同名仓库各自一张卡
			st.Repos[i].Path = path
			if uploaded {
				st.Repos[i].LastUpload = time.Now().Format(time.RFC3339)
			}
			_ = s.store.Save(st)
			return
		}
	}
	row := PairedRepo{Name: name, Kind: kind, Path: path}
	if uploaded {
		row.LastUpload = time.Now().Format(time.RFC3339)
	}
	st.Repos = append(st.Repos, row)
	_ = s.store.Save(st)
}

// HomeStatus 汇总每张卡片的本地状态；远端检查走 CheckRemote 异步补充。
func (s *Service) HomeStatus() HomeView {
	u, _, e := s.begin(false)
	if e != nil {
		return HomeView{}
	}
	defer s.done()
	s.mu.Lock()
	offline := s.offline
	repos := s.store.Load().Repos
	s.mu.Unlock()
	v := HomeView{User: u.Login, Offline: offline, Cards: []CardView{}}
	for _, r := range repos {
		local := s.localState(r.Path)
		canExport := r.Kind == "group" && (local == "clean" || local == "dirty" || local == "merging") &&
			validSlug(u.Login) && validSlug(r.Name) && s.verifyOrigin(r.Path, u, r.Name) == nil
		v.Cards = append(v.Cards, CardView{
			Name: r.Name, Kind: r.Kind, Path: r.Path,
			LastUpload: r.LastUpload, Local: local, CanExport: canExport,
		})
	}
	return v
}

func (s *Service) localState(path string) string {
	st, err := os.Lstat(path)
	if err != nil || !st.IsDir() {
		return "missing"
	}
	is, err := s.inspect(path)
	if err != nil || !is {
		return "notgit"
	}
	if _, err := os.Lstat(filepath.Join(path, ".git", "MERGE_HEAD")); err == nil {
		return "merging"
	}
	b, err := s.git(path, User{}, "", "status", "--porcelain")
	if err != nil {
		return "notgit"
	}
	if len(b) > 0 {
		return "dirty"
	}
	return "clean"
}

// ForgetRepo 只移除指定类型的项目卡片，不动磁盘文件。
func (s *Service) ForgetRepo(name, kind string) error {
	if _, _, e := s.begin(false); e != nil {
		return e
	}
	defer s.done()
	s.mu.Lock()
	defer s.mu.Unlock()
	st := s.store.Load()
	kept := make([]PairedRepo, 0, len(st.Repos))
	for _, r := range st.Repos {
		if r.Name != name || r.Kind != kind {
			kept = append(kept, r)
		}
	}
	st.Repos = kept
	return s.store.Save(st)
}
