package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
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

// registerPairing 登记或更新本机副本。个人与小组同名仓库各自一张卡。
func (s *Service) registerPairing(path, name, kind string, uploaded bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	st := s.store.Load()
	st.Token, st.User, st.Group = s.token, s.user, s.group
	i := s.pairingIndex(st.Repos, name, kind)
	if i < 0 {
		i = len(st.Repos)
		st.Repos = append(st.Repos, PairedRepo{Name: name})
	}
	st.Repos[i].Kind = kind
	if st.Repos[i].Path != path {
		st.Repos[i].Path = path
		st.Repos[i].LastUpload = ""
	}
	if uploaded {
		st.Repos[i].LastUpload = time.Now().Format(time.RFC3339)
	}
	if err := s.store.Save(st); err != nil {
		return errors.New("无法将本机副本添加到「我的项目」。请检查用户目录的写入权限。")
	}
	return nil
}

func (s *Service) pairingIndex(repos []PairedRepo, name, kind string) int {
	personal := -1
	for i, repo := range repos {
		if !strings.EqualFold(repo.Name, name) {
			continue
		}
		if repo.Kind == kind {
			return i
		}
		if repo.Kind == "personal" {
			personal = i
		}
	}
	// 组长把自己的仓库连接为小组时，可复用原来的个人卡片。
	if kind == "group" && s.isActiveGroup(s.user, name) {
		return personal
	}
	return -1
}

func (s *Service) pairingKind(fullName string) string {
	if strings.EqualFold(s.group.Full, fullName) {
		return "group"
	}
	return "personal"
}

// OpenLocalProject 从所选目录的 origin 恢复关联，只写应用会话。
func (s *Service) OpenLocalProject(dir string) error {
	u, _, err := s.begin(true)
	if err != nil {
		return err
	}
	defer s.done()
	info, err := s.folderInfo(u, dir)
	if err != nil {
		return err
	}
	if info.Kind != "paired" {
		return errors.New("请选择已连接本人码云仓库或当前小组的项目根目录。如果是小组副本，请先连接对应小组。")
	}
	return s.registerPairing(info.Path, info.Repo, s.pairingKind(info.Remote), false)
}

func (s *Service) rememberDownload(row DownloadResult, repo Repo) DownloadResult {
	path := row.Path
	if row.CanUpdate {
		path = row.Destination
	}
	if path == "" {
		return row
	}
	owner, name, _ := repoParts(repo.Full)
	kind := s.pairingKind(repo.Full)
	repos := s.store.Load().Repos
	if i := s.pairingIndex(repos, name, kind); i >= 0 && repos[i].Path != path {
		current, err := s.checkedWorkRepo(repos[i].Path)
		if err == nil && current != path && s.verifyOrigin(current, User{Login: owner}, name) == nil {
			row.Reason = fmt.Sprintf("「我的项目」已关联另一处副本 %s。若要切换，请点「打开本机副本」并选择所需目录。", current)
			return row
		}
	}
	if err := s.registerPairing(path, name, kind, false); err != nil {
		row.Reason = err.Error()
	}
	return row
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
