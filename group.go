package main

import (
	"errors"
	"net/url"
	"strings"
)

type GroupInfo struct {
	Full  string `json:"full_name"`
	URL   string `json:"url"`
	Owner bool   `json:"owner"`
}

func repoParts(full string) (string, string, bool) {
	a, b, ok := strings.Cut(full, "/")
	return a, b, ok && validSlug(a) && validSlug(b)
}

func groupFromLink(input string) (string, error) {
	bad := errors.New("请粘贴组长在码云助手点「复制仓库链接」得到的地址，例如 https://gitee.com/team-leader/project-demo。如果收到的是码云邀请链接，请先在浏览器打开它并接受邀请")
	v, e := url.Parse(strings.TrimSpace(input))
	if e != nil || v.Scheme != "https" || !strings.EqualFold(v.Host, "gitee.com") || v.User != nil || v.RawQuery != "" || v.ForceQuery || v.Fragment != "" || v.RawPath != "" {
		return "", bad
	}
	full := strings.TrimSuffix(strings.TrimPrefix(v.Path, "/"), "/")
	if strings.HasSuffix(strings.ToLower(full), ".git") {
		full = full[:len(full)-4]
	}
	if _, _, ok := repoParts(full); !ok {
		return "", bad
	}
	return full, nil
}

func (s *Service) GroupConnect(link string) (GroupInfo, error) {
	u, k, e := s.begin(true)
	if e != nil {
		return GroupInfo{}, e
	}
	defer s.done()
	full, e := groupFromLink(link)
	if e != nil {
		return GroupInfo{}, e
	}
	owner, name, _ := repoParts(full)
	r, e := s.get(User{Login: owner}, k, name)
	if errors.Is(e, missing) {
		return GroupInfo{}, errors.New("找不到小组仓库，或组长还未在码云授予当前账号访问权限")
	}
	if e != nil {
		return GroupInfo{}, e
	}
	info := GroupInfo{r.Full, "https://gitee.com/" + r.Full, strings.EqualFold(u.Login, owner)}
	s.mu.Lock()
	s.group = info
	s.mu.Unlock()
	return info, nil
}

func (s *Service) GroupCreateWithVisibility(name, visibility string) (GroupInfo, error) {
	if err := validateVisibility(visibility); err != nil {
		return GroupInfo{}, err
	}
	u, k, e := s.begin(true)
	if e != nil {
		return GroupInfo{}, e
	}
	defer s.done()
	name = strings.TrimSpace(name)
	if _, e = s.get(u, k, name); e == nil {
		return GroupInfo{}, errors.New("同名仓库已存在，可粘贴它的码云地址")
	}
	if !errors.Is(e, missing) {
		return GroupInfo{}, e
	}
	repo, e := s.create(u, k, name, visibility, true)
	if e != nil {
		return GroupInfo{}, e
	}
	info := GroupInfo{repo.Full, "https://gitee.com/" + repo.Full, true}
	s.mu.Lock()
	s.group = info
	s.mu.Unlock()
	return info, nil
}

func (s *Service) GroupDownload(parent string) (DownloadResult, error) {
	u, k, e := s.begin(true)
	if e != nil {
		return DownloadResult{}, e
	}
	defer s.done()
	owner, n, ok := repoParts(s.group.Full)
	if !ok {
		return DownloadResult{}, errors.New("请先连接小组仓库")
	}
	if strings.TrimSpace(parent) == "" {
		return DownloadResult{}, errors.New("请选择保存位置")
	}
	p, e := canonical(parent)
	if e != nil {
		return DownloadResult{}, e
	}
	r, e := s.get(User{Login: owner}, k, n)
	if e != nil {
		return DownloadResult{}, e
	}
	row := s.downloadRepo(p, u, k, r)
	if row.Path != "" {
		s.registerPairing(row.Path, row.Repo, "group", false)
	} else if row.CanUpdate {
		s.registerPairing(row.Destination, row.Repo, "group", false)
	}
	return row, nil
}

func (s *Service) GroupInvitePage() error {
	u, _, e := s.begin(true)
	if e != nil {
		return e
	}
	defer s.done()
	owner, _, ok := repoParts(s.group.Full)
	if !ok || !strings.EqualFold(owner, u.Login) {
		return errors.New("请由组长打开码云邀请成员")
	}
	if s.open == nil {
		return errors.New("浏览器不可用，请在码云仓库的成员管理页面邀请")
	}
	return s.open(s.group.URL + "/team")
}

// Only the user's own origin or the exact active group may be used.
func (s *Service) scopedOrigin(u User, origin string) (User, string) {
	if n := pairedName(u, origin); n != "" {
		return u, n
	}
	memberOwner, memberRepo, ok := repoParts(s.group.Full)
	if !ok {
		return User{}, ""
	}
	owner := User{Login: memberOwner}
	if n := pairedName(owner, origin); strings.EqualFold(n, memberRepo) {
		return owner, n
	}
	return User{}, ""
}

func (s *Service) groupOwnerForUpload(p string, u User, n string) User {
	owner, repo, ok := repoParts(s.group.Full)
	if ok && strings.EqualFold(n, repo) && s.verifyOrigin(p, User{Login: owner}, repo) == nil {
		return User{Login: owner}
	}
	return u
}

// A member may push only from the shared base. A second change after this check
// is still rejected by Git's ordinary (non-force) push.
func (s *Service) groupReady(p string, u User, k string, owner User, n, branch string) error {
	if branch == "" {
		return errors.New("小组仓库还没有默认分支，请组长先在码云初始化")
	}
	if _, e := s.git(p, u, "", "check-ref-format", "refs/heads/"+branch); e != nil {
		return errors.New("小组仓库的默认分支无效")
	}
	ref, e := s.git(p, u, "", "symbolic-ref", "--quiet", "--short", "HEAD")
	if e != nil || strings.TrimSpace(string(ref)) != branch {
		return errors.New("请在小组仓库的默认分支上上传")
	}
	s.log("git fetch｜检查是否有组员先上传了新版本")
	if _, e = s.git(p, u, k, "fetch", "--no-tags", remoteURL(owner, n), "refs/heads/"+branch); e != nil {
		return e
	}
	out, e := s.git(p, u, "", "rev-list", "--count", "HEAD..FETCH_HEAD")
	if e != nil {
		return e
	}
	if strings.TrimSpace(string(out)) != "0" {
		return errors.New("组员已上传新版。若本机有改动，请先点「仅保存到本机」，然后点「下载最新版本」合并，最后再上传。")
	}
	return nil
}

func (s *Service) GroupCopyLink() error {
	_, _, e := s.begin(true)
	if e != nil {
		return e
	}
	defer s.done()
	if s.group.URL == "" || s.copy == nil || !s.copy(s.group.URL) {
		return errors.New("无法复制，请手动复制界面上的仓库地址")
	}
	return nil
}

func (s *Service) OpenTokenPage() error {
	if s.open == nil {
		return errors.New("浏览器不可用，请访问 https://gitee.com/profile/personal_access_tokens")
	}
	return s.open("https://gitee.com/profile/personal_access_tokens")
}

func (s *Service) isActiveGroup(owner User, n string) bool {
	return strings.EqualFold(s.group.Full, owner.Login+"/"+n)
}
