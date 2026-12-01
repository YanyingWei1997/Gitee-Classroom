package main

import (
	"crypto/rand"
	"errors"
)

// 当前登录会话只保留最近一次预览。导出读取同一份报表，不重新读取远端版本或名单。
type cachedGroupReport struct {
	id, dir, name string
	owner         User
	report        groupReport
}

type GroupContributionPreview struct {
	ID           string                    `json:"id"`
	Repo         string                    `json:"repo"`
	Branch       string                    `json:"branch"`
	Head         string                    `json:"head"`
	Baseline     string                    `json:"baseline"`
	CapturedAt   string                    `json:"captured_at"`
	RosterSource string                    `json:"roster_source"`
	Commits      int                       `json:"commits"`
	Unmatched    int                       `json:"unmatched"`
	Members      []GroupContributionMember `json:"members"`
}

type GroupContributionMember struct {
	Login   string `json:"login"`
	Commits int    `json:"commits"`
	Merges  int    `json:"merges"`
	Pending int    `json:"pending"`
	Status  string `json:"status"`
}

type GroupContributionEntry struct {
	ID          string   `json:"id"`
	Type        string   `json:"type"`
	Name        string   `json:"name"`
	Attribution string   `json:"attribution"`
	Account     string   `json:"account"`
	Date        string   `json:"date"`
	Subject     string   `json:"subject"`
	Files       []string `json:"files"`
	FileCount   int      `json:"file_count"`
}

type GroupContributionPage struct {
	Rows  []GroupContributionEntry `json:"rows"`
	Total int                      `json:"total"`
}

func (s *Service) PreviewGroupReport(dir, name, roster, baseline string) (GroupContributionPreview, error) {
	u, token, err := s.begin(true)
	if err != nil {
		return GroupContributionPreview{}, err
	}
	defer s.done()
	if err := s.checkReportPair(dir, name, u); err != nil {
		return GroupContributionPreview{}, err
	}
	report, err := s.loadGroupReport(u, token, name, roster, baseline)
	if err != nil {
		return GroupContributionPreview{}, err
	}
	id := rand.Text()
	s.mu.Lock()
	if s.user != u || s.token != token {
		s.mu.Unlock()
		return GroupContributionPreview{}, errors.New("登录已变化，请重新查看贡献记录")
	}
	s.reportPreview = &cachedGroupReport{id: id, dir: dir, name: name, owner: u, report: report}
	s.mu.Unlock()
	members := make([]GroupContributionMember, 0, len(report.Members))
	for _, m := range report.Members {
		members = append(members, GroupContributionMember{m.Login, m.Commits, m.Merges, m.Pending, m.status()})
	}
	return GroupContributionPreview{
		ID: id, Repo: report.Repo, Branch: reportCellText(report.Branch, token), Head: report.Head,
		Baseline: report.Baseline, CapturedAt: report.CapturedAt, RosterSource: report.RosterSource,
		Commits: len(report.Commits), Unmatched: report.Unmatched, Members: members,
	}, nil
}

const groupContributionPageSize = 20

func (s *Service) GroupReportPage(id, account string, offset int) (GroupContributionPage, error) {
	if offset < 0 || offset > reportLimit {
		return GroupContributionPage{}, errors.New("记录分页超出范围")
	}
	cached, token, err := s.currentGroupReport(id)
	if err != nil {
		return GroupContributionPage{}, err
	}
	page := GroupContributionPage{Rows: []GroupContributionEntry{}}
	for _, c := range cached.report.Commits {
		if account != "" && account != c.Account && !(account == "!unmatched" && c.Account == "") {
			continue
		}
		page.Total++
		if page.Total <= offset || len(page.Rows) == groupContributionPageSize {
			continue
		}
		files := make([]string, 0, min(len(c.Paths), 12))
		for _, name := range c.Paths[:cap(files)] {
			files = append(files, sanitize(reportCellText(name, token), ""))
		}
		page.Rows = append(page.Rows, GroupContributionEntry{
			ID: c.SHA, Type: c.label(), Name: sanitize(reportCellText(c.Name, token), ""),
			Attribution: c.Attribution, Account: c.Account, Date: c.Date,
			Subject: sanitize(reportCellText(c.Subject, token), ""), Files: files, FileCount: len(c.Paths),
		})
	}
	return page, nil
}

func (s *Service) ExportGroupReportPreview(id string) (GroupReportResult, error) {
	u, _, err := s.begin(true)
	if err != nil {
		return GroupReportResult{}, err
	}
	defer s.done()
	cached, token, err := s.currentGroupReport(id)
	if err != nil {
		return GroupReportResult{}, err
	}
	if err := s.checkReportPair(cached.dir, cached.name, u); err != nil {
		return GroupReportResult{}, err
	}
	path, err := s.chooseGroupReportFile(cached.name)
	if err != nil || path == "" {
		return GroupReportResult{}, err
	}
	return s.saveGroupReport(path, cached.report, token)
}

func (s *Service) currentGroupReport(id string) (*cachedGroupReport, string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	cached := s.reportPreview
	if cached == nil || cached.id != id || s.token == "" || s.user != cached.owner {
		return nil, "", errors.New("贡献预览已失效，请重新打开")
	}
	return cached, s.token, nil
}

func (m reportMember) status() string {
	if m.Commits+m.Merges > 0 {
		return "发现可归属记录"
	}
	if m.Pending > 0 {
		return "仅有同名待核对"
	}
	return "未找到可归属记录"
}

func (c reportCommit) label() string {
	if c.Merge {
		return "合并者"
	}
	return "提交作者"
}
