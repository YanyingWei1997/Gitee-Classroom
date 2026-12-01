package main

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

const reportLimit = 5000

var reportSHA = regexp.MustCompile(`^(?:[0-9a-f]{40}|[0-9a-f]{64})$`)
var reportAccountEmail = regexp.MustCompile(`^gitee-([1-9][0-9]*)@users\.noreply\.invalid$`)

type reportMember struct {
	User
	Commits, Merges, Pending int
	Examples                 []string
}

type reportCommit struct {
	SHA, Parent, Name, Email, Date, Subject string
	Merge                                   bool
	Paths                                   []string
	Account, Attribution                    string
}

type groupReport struct {
	Repo, Branch, Head, Baseline, CapturedAt, RosterSource string
	Members                                                []reportMember
	Commits                                                []reportCommit
	Unmatched                                              int
}

type GroupReportResult struct {
	Path    string `json:"path"`
	Branch  string `json:"branch"`
	Head    string `json:"head"`
	Commits int    `json:"commits"`
}

// ExportGroupReport 只读取码云默认分支。文件保存由原生对话框授权，不写入项目副本。
func (s *Service) ExportGroupReport(dir, name, rosterText, baseline string) (GroupReportResult, error) {
	var result GroupReportResult
	u, token, err := s.begin(true)
	if err != nil {
		return result, err
	}
	defer s.done()
	if err := s.checkReportPair(dir, name, u); err != nil {
		return result, err
	}
	path, err := s.chooseGroupReportFile(name)
	if err != nil || path == "" {
		return result, err
	}
	report, err := s.loadGroupReport(u, token, name, rosterText, baseline)
	if err != nil {
		return result, err
	}
	return s.saveGroupReport(path, report, token)
}

func (s *Service) chooseGroupReportFile(name string) (string, error) {
	if s.save == nil {
		return "", errors.New("无法打开文件保存窗口")
	}
	path, err := s.save(name + "-小组贡献记录-" + time.Now().Format("2006-01-02_150405") + ".xlsx")
	if err != nil {
		return "", errors.New("无法选择保存位置，请重试")
	}
	if path == "" {
		return "", nil
	}
	if !strings.EqualFold(filepath.Ext(path), ".xlsx") {
		path += ".xlsx"
	}
	if _, err := s.checkedReportDestination(path); err != nil {
		return "", err
	}
	return path, nil
}

func (s *Service) loadGroupReport(u User, token, name, rosterText, baseline string) (groupReport, error) {
	roster, err := parseReportRoster(rosterText)
	if err != nil {
		return groupReport{}, err
	}
	baseline = strings.ToLower(strings.TrimSpace(baseline))
	if baseline != "" && !reportSHA.MatchString(baseline) {
		return groupReport{}, errors.New("请粘贴起始版本的完整 Git 提交 ID，或留空")
	}
	repo, err := s.get(u, token, name)
	if err != nil {
		return groupReport{}, err
	}
	if repo.Empty || repo.Branch == "" {
		return groupReport{}, errors.New("码云默认分支还没有版本，请先上传项目")
	}
	members, source, err := s.reportMembers(u, token, repo.Full, roster)
	if err != nil {
		return groupReport{}, err
	}
	report := groupReport{Repo: repo.Full, Branch: repo.Branch, Baseline: baseline, Members: members, RosterSource: source}
	s.log("git fetch｜读取码云小组仓库的默认分支，不会更新本机项目")
	if err := s.readReportSnapshot(u, token, name, &report); err != nil {
		return groupReport{}, err
	}
	report.attribute()
	for i := range report.Commits {
		report.Commits[i].Email = "" // 完成归属后不保留原始邮箱
	}
	return report, nil
}

func (s *Service) saveGroupReport(path string, report groupReport, token string) (GroupReportResult, error) {
	checked, err := s.checkedReportDestination(path)
	if err != nil {
		return GroupReportResult{}, err
	}
	if err := writeGroupWorkbookFile(checked, report, token); err != nil {
		return GroupReportResult{}, err
	}
	return GroupReportResult{Path: path, Branch: report.Branch, Head: report.Head, Commits: len(report.Commits)}, nil
}

func (s *Service) checkReportPair(dir, name string, u User) error {
	ownerOnly := errors.New("只有仓库所有者能从小组项目卡片导出贡献记录")
	if !validSlug(u.Login) || !validSlug(name) || !slices.ContainsFunc(s.store.Load().Repos, func(r PairedRepo) bool {
		return r.Kind == "group" && r.Name == name && r.Path == dir
	}) {
		return ownerOnly
	}
	p, err := workFolder(dir)
	if err != nil {
		return err
	}
	ok, err := s.inspect(p)
	if err != nil {
		return err
	}
	if !ok || s.verifyOrigin(p, u, name) != nil {
		return ownerOnly
	}
	return nil
}

func (s *Service) checkedReportDestination(path string) (string, error) {
	parent, err := canonical(filepath.Dir(path))
	if err != nil {
		return "", errors.New("找不到保存位置，请换一个文件夹")
	}
	path = filepath.Join(parent, filepath.Base(path))
	// 最终仍用独占创建防止竞争覆盖。
	if _, err := os.Lstat(path); err == nil {
		return "", errors.New("同名文件已存在，原文件未改动。请选择新的文件名")
	} else if !errors.Is(err, os.ErrNotExist) {
		return "", errors.New("无法读取保存位置，请换一个文件夹")
	}
	var projects []os.FileInfo
	for _, p := range s.store.Load().Repos {
		if info, err := os.Stat(p.Path); err == nil {
			projects = append(projects, info)
		}
	}
	for dir := parent; ; dir = filepath.Dir(dir) {
		info, err := os.Stat(dir)
		if err != nil {
			return "", errors.New("无法读取保存位置，请换一个文件夹")
		}
		if slices.ContainsFunc(projects, func(project os.FileInfo) bool { return os.SameFile(project, info) }) {
			return "", errors.New("请把贡献记录保存到项目文件夹外，避免误上传成员记录")
		}
		if filepath.Dir(dir) == dir {
			return path, nil
		}
	}
}

func parseReportRoster(text string) ([]string, error) {
	if len(text) > 20000 {
		return nil, errors.New("课程名单过长，最多可填写 200 个码云账号")
	}
	var roster []string
	seen := map[string]bool{}
	for line := range strings.Lines(text) {
		login := strings.TrimSpace(line)
		if login == "" {
			continue
		}
		if !validSlug(login) {
			return nil, errors.New("课程名单请每行填写一个码云账号，不要填写姓名、邮箱或仓库链接")
		}
		key := strings.ToLower(login)
		if !seen[key] {
			roster = append(roster, login)
			seen[key] = true
		}
	}
	if len(roster) > 200 {
		return nil, errors.New("课程名单最多可填写 200 个码云账号")
	}
	return roster, nil
}

func (s *Service) reportMembers(owner User, token, full string, roster []string) ([]reportMember, string, error) {
	users := map[string]User{strings.ToLower(owner.Login): owner}
	const pageSize, maxPages = 100, 10
	for page := 1; ; page++ {
		var batch []User
		path := fmt.Sprintf("/repos/%s/collaborators?per_page=%d&page=%d", full, pageSize, page)
		if err := s.request("GET", path, token, nil, &batch); err != nil {
			return nil, "", fmt.Errorf("无法获取码云仓库成员名单：%w", err)
		}
		if batch == nil || len(batch) > pageSize {
			return nil, "", errors.New("码云未返回可用的仓库成员名单")
		}
		if page > maxPages && len(batch) != 0 {
			return nil, "", errors.New("仓库成员过多，无法安全载入完整名单")
		}
		for _, member := range batch {
			if !validSlug(member.Login) || member.ID < 1 {
				return nil, "", errors.New("码云返回的仓库成员名单不完整，请稍后重试")
			}
			key := strings.ToLower(member.Login)
			if prev, ok := users[key]; ok && prev.ID != member.ID {
				return nil, "", errors.New("码云成员名单在读取期间发生变化，请重试")
			}
			users[key] = member
		}
		if len(batch) < pageSize {
			return reportRoster(users, roster)
		}
	}
}

func reportRoster(users map[string]User, roster []string) ([]reportMember, string, error) {
	members := make([]reportMember, 0, len(users))
	source := "导出时的码云仓库成员（含所有者）"
	if len(roster) == 0 {
		for _, user := range users {
			roster = append(roster, user.Login)
		}
		slices.SortFunc(roster, func(a, b string) int { return strings.Compare(strings.ToLower(a), strings.ToLower(b)) })
	} else {
		source = "手动填写的课程名单；仅用码云仓库成员核对账号编号"
	}
	ids := map[int64]bool{}
	for _, login := range roster {
		user, ok := users[strings.ToLower(login)]
		if !ok {
			user = User{Login: login}
		} else if ids[user.ID] {
			return nil, "", errors.New("码云成员名单在读取期间发生变化，请重试")
		}
		if ok {
			ids[user.ID] = true
		}
		members = append(members, reportMember{User: user})
	}
	return members, source, nil
}

func (s *Service) readReportSnapshot(u User, token, name string, report *groupReport) error {
	dir, err := os.MkdirTemp("", "classroom-report-")
	if err != nil {
		return errors.New("无法准备临时导出目录，请检查磁盘空间")
	}
	defer os.RemoveAll(dir)
	if _, err := s.git(dir, User{}, "", "init", "--bare"); err != nil {
		return err
	}
	branch := "refs/heads/" + report.Branch
	if _, err := s.git(dir, User{}, "", "check-ref-format", branch); err != nil {
		return errors.New("码云返回的默认分支名称无效")
	}
	if _, err := s.git(dir, u, token, "fetch", "--no-tags", remoteURL(u, name), branch); err != nil {
		return err
	}
	head, err := s.git(dir, User{}, "", "rev-parse", "--verify", "FETCH_HEAD^{commit}")
	report.Head = strings.TrimSpace(string(head))
	if err != nil || !reportSHA.MatchString(report.Head) {
		return errors.New("未能确定码云默认分支的版本")
	}
	report.CapturedAt = time.Now().Format(time.RFC3339)
	revision := report.Head
	if report.Baseline != "" {
		if _, err := s.git(dir, User{}, "", "merge-base", "--is-ancestor", report.Baseline, report.Head); err != nil {
			return errors.New("起始版本不在这次导出的码云默认分支历史里，请核对提交 ID")
		}
		revision = report.Baseline + ".." + report.Head
	}
	commits, err := s.readReportCommits(dir, revision)
	if err != nil {
		return err
	}
	report.Commits = commits
	return nil
}

func (s *Service) readReportCommits(dir, revision string) ([]reportCommit, error) {
	const fieldCount = 9
	const format = "tformat:%H%x00%P%x00%an%x00%ae%x00%aI%x00%cn%x00%ce%x00%cI%x00%s"
	log, err := s.git(dir, User{}, "", "log", "--topo-order", "-z", "--max-count="+strconv.Itoa(reportLimit+1), "--format="+format, revision, "--")
	if err != nil {
		return nil, err
	}
	fields := bytes.Split(bytes.TrimSuffix(log, []byte{0}), []byte{0})
	if len(log) == 0 {
		return nil, nil
	}
	if len(fields)%fieldCount != 0 {
		return nil, errors.New("无法读取完整的 Git 提交记录")
	}
	if len(fields)/fieldCount > reportLimit {
		return nil, fmt.Errorf("范围内超过 %d 条提交。请填写更近的起始版本，再导出完整记录", reportLimit)
	}
	commits := make([]reportCommit, 0, len(fields)/fieldCount)
	var input strings.Builder
	for i := 0; i < len(fields); i += fieldCount {
		parent, rest, merge := strings.Cut(string(fields[i+1]), " ")
		sha := string(fields[i])
		if !reportSHA.MatchString(sha) || (parent != "" && !reportSHA.MatchString(parent)) || (merge && rest == "") {
			return nil, errors.New("Git 返回了无效的提交记录")
		}
		actor := i + 2
		if merge {
			actor = i + 5
		}
		c := reportCommit{SHA: sha, Parent: parent, Name: string(fields[actor]), Email: string(fields[actor+1]), Date: string(fields[actor+2]), Subject: string(fields[i+8]), Merge: merge}
		commits = append(commits, c)
		input.WriteString(sha)
		if parent != "" {
			input.WriteString(" " + parent)
		}
		input.WriteByte('\n')
	}
	// 批量比较每条提交与第一个父版本；不跳过从其他分支合入的原始提交。
	diffs, err := s.gitInput(dir, User{}, "", strings.NewReader(input.String()), "diff-tree", "--stdin", "--format=tformat:%x00%H", "-r", "-z", "--name-only", "--root", "--no-renames", "--always")
	if err != nil {
		return nil, err
	}
	if err := reportDiffPaths(diffs, commits); err != nil {
		return nil, err
	}
	return commits, nil
}

func reportDiffPaths(diffs []byte, commits []reportCommit) error {
	fields := bytes.Split(bytes.TrimSuffix(diffs, []byte{0}), []byte{0})
	invalid := errors.New("无法读取完整的 Git 文件变更清单")
	for i := range commits {
		if len(fields) < 2 || len(fields[0]) != 0 || string(fields[1]) != commits[i].SHA {
			return invalid
		}
		fields = fields[2:]
		first := true
		for len(fields) > 0 && len(fields[0]) != 0 {
			path := string(fields[0])
			if first {
				path = strings.TrimPrefix(path, "\n") // Git 在首个文件名前写一行分隔符
				first = false
			}
			commits[i].Paths = append(commits[i].Paths, path)
			fields = fields[1:]
		}
	}
	if len(fields) != 0 {
		return invalid
	}
	return nil
}

func (r *groupReport) attribute() {
	byID, byLogin := map[int64]*reportMember{}, map[string]*reportMember{}
	for i := range r.Members {
		m := &r.Members[i]
		if m.ID > 0 {
			byID[m.ID] = m
		}
		byLogin[strings.ToLower(m.Login)] = m
	}
	for i := range r.Commits {
		c := &r.Commits[i]
		if parts := reportAccountEmail.FindStringSubmatch(c.Email); len(parts) != 0 {
			id, _ := strconv.ParseInt(parts[1], 10, 64)
			if m := byID[id]; m != nil {
				c.Account, c.Attribution = m.Login, "账号编号匹配；未验证身份"
				m.addCommit(*c)
				continue
			}
		}
		if m := byLogin[strings.ToLower(c.Name)]; m != nil {
			c.Account, c.Attribution = m.Login, "仅名称相同；待核对"
			m.Pending++
		} else {
			c.Attribution = "未匹配名单；待核对"
			r.Unmatched++
		}
	}
}

func (m *reportMember) addCommit(c reportCommit) {
	label := "提交"
	if c.Merge {
		m.Merges++
		label = "合并"
	} else {
		m.Commits++
	}
	if len(m.Examples) < 3 {
		m.Examples = append(m.Examples, label+" · "+c.Subject)
	}
}
