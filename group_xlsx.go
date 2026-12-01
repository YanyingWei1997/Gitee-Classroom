package main

import (
	"errors"
	"io"
	"net/url"
	"os"
	"strconv"
	"strings"

	"github.com/xuri/excelize/v2"
)

const (
	memberSheet = "成员汇总"
	commitSheet = "提交明细"
)

func writeGroupWorkbookFile(path string, report groupReport, token string) error {
	file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if errors.Is(err, os.ErrExist) {
		return errors.New("同名文件已存在，原文件未改动。请选择新的文件名")
	}
	if err != nil {
		return errors.New("无法创建 Excel 文件，请换一个保存位置")
	}
	writeErr := writeGroupWorkbook(file, report, token)
	closeErr := file.Close()
	if writeErr != nil || closeErr != nil {
		if err := os.Remove(path); err != nil {
			return errors.New("Excel 未完整保存，且无法清理未完成文件，请在保存位置检查")
		}
		return errors.New("Excel 未完整保存，请检查磁盘空间后重试")
	}
	return nil
}

type reportWorkbook struct {
	file               *excelize.File
	token              string
	head, plain, title int
	link               int
	err                error
}

func writeGroupWorkbook(w io.Writer, r groupReport, token string) error {
	f := excelize.NewFile()
	defer f.Close()
	if err := f.SetSheetName("Sheet1", memberSheet); err != nil {
		return err
	}
	if _, err := f.NewSheet(commitSheet); err != nil {
		return err
	}
	x := reportWorkbook{file: f, token: token}
	x.head = x.style("FFFFFF", "2C5582", 11, true, false)
	x.plain = x.style("223347", "", 11, false, false)
	x.title = x.style("244769", "EAF1F8", 15, true, false)
	x.link = x.style("205D99", "", 11, false, true)
	x.members(r)
	x.commits(r)
	if x.err != nil {
		return x.err
	}
	return f.Write(w)
}

func (x *reportWorkbook) style(color, fill string, size float64, bold, link bool) int {
	s := &excelize.Style{
		Font:      &excelize.Font{Family: "Arial", Color: color, Size: size, Bold: bold},
		Alignment: &excelize.Alignment{Vertical: "top", WrapText: true},
	}
	if fill != "" {
		s.Fill = excelize.Fill{Type: "pattern", Pattern: 1, Color: []string{fill}}
	}
	if link {
		s.Font.Underline = "single"
	}
	id, err := x.file.NewStyle(s)
	x.check(err)
	return id
}

func (x *reportWorkbook) check(err error) {
	if x.err == nil {
		x.err = err
	}
}

func (x *reportWorkbook) row(sheet string, row int, vals ...any) {
	for i, val := range vals {
		if text, ok := val.(string); ok {
			vals[i] = reportCellText(text, x.token)
		}
	}
	// SetSheetRow stores these strings as text cells, never as formulas.
	x.check(x.file.SetSheetRow(sheet, "A"+strconv.Itoa(row), &vals))
}

func (x *reportWorkbook) layout(sheet string, header, last int, widths []float64) {
	for i, width := range widths {
		col := string(rune('A' + i))
		x.check(x.file.SetColWidth(sheet, col, col, width))
	}
	end := string(rune('A'+len(widths)-1)) + strconv.Itoa(last)
	headerCell := "A" + strconv.Itoa(header)
	x.check(x.file.SetCellStyle(sheet, "A1", end, x.plain))
	x.check(x.file.SetCellStyle(sheet, headerCell, string(rune('A'+len(widths)-1))+strconv.Itoa(header), x.head))
	x.check(x.file.SetRowHeight(sheet, header, 28))
	if last > header {
		x.check(x.file.AutoFilter(sheet, headerCell+":"+end, nil))
	}
	x.check(x.file.SetPanes(sheet, &excelize.Panes{Freeze: true, YSplit: header, TopLeftCell: "A" + strconv.Itoa(header+1), ActivePane: "bottomLeft"}))
}

func (x *reportWorkbook) members(r groupReport) {
	const header = 11
	x.row(memberSheet, 1, "小组贡献记录 · 成员汇总")
	x.row(memberSheet, 2, "码云仓库", r.Repo)
	x.row(memberSheet, 3, "共享分支", r.Branch)
	x.row(memberSheet, 4, "版本快照", r.Head)
	baseline := r.Baseline
	if baseline == "" {
		baseline = "未指定，包含默认分支的全部可见历史（可能含初始化或模板记录）"
	}
	x.row(memberSheet, 5, "排除的起始版本", baseline)
	x.row(memberSheet, 6, "取回时间", r.CapturedAt)
	x.row(memberSheet, 7, "名单来源", r.RosterSource)
	x.row(memberSheet, 8, "记录范围", "仅统计此快照可追溯的提交，每个 Git 提交 ID 只计一次。合并单独计数，文件清单以第一个父版本为对照。")
	x.row(memberSheet, 9, "待核对", strconv.Itoa(r.Unmatched)+" 条未匹配名单。仅名称相同的记录单列，不计入成员的普通提交或合并。Git 身份可自填；记录不代表实际上传人或贡献大小。")
	x.row(memberSheet, 10, "评分说明", "仅供人工核对，不自动算分。文档讨论、线下协作等可能不在仓库里；请结合实际分工与成果判断。")
	x.row(memberSheet, header, "码云账号", "普通提交", "合并", "同名待核对", "仓库记录状态", "近期记录示例（最多 3 条）")
	for i, m := range r.Members {
		x.row(memberSheet, header+1+i, m.Login, m.Commits, m.Merges, m.Pending, m.status(), strings.Join(m.Examples, "\n"))
	}
	x.layout(memberSheet, header, header+len(r.Members), []float64{25, 14, 12, 15, 25, 59})
	x.check(x.file.MergeCell(memberSheet, "A1", "F1"))
	x.check(x.file.SetCellStyle(memberSheet, "A1", "F1", x.title))
	x.check(x.file.SetRowHeight(memberSheet, 1, 31))
	for i := 2; i < header; i++ {
		row := strconv.Itoa(i)
		x.check(x.file.MergeCell(memberSheet, "B"+row, "F"+row))
		if i >= 8 {
			x.check(x.file.SetRowHeight(memberSheet, i, 28))
		}
	}
	if reportSHA.MatchString(r.Head) {
		x.href(memberSheet, "B4", r.Repo, r.Head, "F4")
	}
	for i, m := range r.Members {
		if len(m.Examples) > 0 {
			x.check(x.file.SetRowHeight(memberSheet, header+1+i, float64(10+17*len(m.Examples))))
		}
	}
}

func (x *reportWorkbook) commits(r groupReport) {
	x.row(commitSheet, 1, "记录类型", "Git 记录的名字", "名单账号", "归属说明", "Git 记录时间", "提交说明", "文件数", "涉及文件", "提交 ID（点此核对）")
	for i, c := range r.Commits {
		paths := strings.Join(c.Paths, "\n")
		if len(paths) > 27000 {
			paths = strings.ToValidUTF8(paths[:27000], "�") + "\n…（清单过长，请点开提交核对完整内容）"
		}
		x.row(commitSheet, i+2, c.label(), c.Name, c.Account, c.Attribution, c.Date, c.Subject, len(c.Paths), paths, c.SHA)
	}
	x.layout(commitSheet, 1, 1+len(r.Commits), []float64{14, 22, 20, 30, 28, 45, 10, 50, 46})
	for i, c := range r.Commits {
		cell := "I" + strconv.Itoa(i+2)
		x.href(commitSheet, cell, r.Repo, c.SHA, cell)
		x.check(x.file.SetRowHeight(commitSheet, i+2, 16*float64(min(max(len(c.Paths), 2), 5))))
	}
}

func (x *reportWorkbook) href(sheet, cell, repo, sha, end string) {
	link := "https://gitee.com/" + repo + "/commit/" + sha
	x.check(x.file.SetCellHyperLink(sheet, cell, link, "External"))
	x.check(x.file.SetCellStyle(sheet, cell, end, x.link))
}

func reportCellText(text, token string) string {
	if token != "" {
		text = strings.ReplaceAll(text, token, "[已隐藏]")
		text = strings.ReplaceAll(text, url.QueryEscape(token), "[已隐藏]")
	}
	// 仅保留 XML 1.0 可用字符。文件名和说明总是文本，包括以等号开头的内容。
	return strings.Map(func(r rune) rune {
		if (r < 32 && r != '\n' && r != '\r' && r != '\t') || r == 0xfffe || r == 0xffff {
			return '�'
		}
		return r
	}, text)
}
