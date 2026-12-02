package main

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"
)

// PullResult 是 PullV2 的结构化结果，Message 可直接显示给学生。
type PullResult struct {
	State     string   `json:"state"` // "uptodate" | "pulled" | "merged" | "conflict" | "blocked"
	Message   string   `json:"message"`
	Conflicts []string `json:"conflicts"`
}

// PullV2 与 Pull 同前置检查；分叉时自动合并，冲突时返回清单交给前端三选一。
// 若仓库已处于合并中间态（学生上次取消了一半），直接恢复冲突处理。
func (s *Service) PullV2(dir string) PullResult {
	u, k, e := s.begin(true)
	if e != nil {
		return PullResult{State: "blocked", Message: e.Error()}
	}
	defer s.done()
	p, e := s.checkedWorkRepo(dir)
	if e != nil {
		return PullResult{State: "blocked", Message: e.Error()}
	}
	if s.midMerge(p, u) {
		files, ferr := s.conflictFiles(p, u)
		if ferr != nil {
			return PullResult{State: "blocked", Message: ferr.Error()}
		}
		if len(files) == 0 {
			return PullResult{State: "conflict", Message: "上次的合并还差最后一步，正在完成。"}
		}
		return PullResult{State: "conflict", Message: "继续上次没选完的冲突：逐个文件选保留哪个版本。", Conflicts: files}
	}
	if e := s.fetchLatest(p, u, k); e != nil {
		return PullResult{State: "blocked", Message: e.Error()}
	}
	return s.applyFetchedV2(p, u)
}

// midMerge 判断仓库是否停在合并中间态（MERGE_HEAD 存在）。
func (s *Service) midMerge(p string, u User) bool {
	_, err := s.git(p, u, "", "rev-parse", "-q", "--verify", "MERGE_HEAD")
	return err == nil
}

func (s *Service) applyFetchedV2(p string, u User) PullResult {
	b, e := s.git(p, u, "", "rev-list", "--left-right", "--count", "HEAD...FETCH_HEAD")
	if e != nil {
		return PullResult{State: "blocked", Message: e.Error()}
	}
	count := strings.Fields(string(b))
	if len(count) != 2 {
		return PullResult{State: "blocked", Message: "无法比较本地和码云的提交"}
	}
	switch {
	case count[0] == "0" && count[1] == "0":
		return PullResult{State: "uptodate", Message: "已经是最新版。"}
	case count[1] == "0":
		return PullResult{State: "uptodate", Message: "本地有还没上传的提交，码云没有新版本，直接点「上传项目」就好。"}
	case count[0] == "0":
		if _, e = s.gitLogged(p, u, "", "git merge --ff-only｜更新本地文件，不覆盖有冲突的提交", "merge", "--ff-only", "FETCH_HEAD"); e != nil {
			return PullResult{State: "blocked", Message: e.Error()}
		}
		s.log("更新完成。")
		return PullResult{State: "pulled", Message: "已下载码云上的最新版本。"}
	}
	if _, e = s.gitLogged(p, u, "", "git merge｜自动合并本地和码云的改动", append(identArgs(u), "merge", "--no-edit", "FETCH_HEAD")...); e == nil {
		s.log("合并完成，两边的改动都保留了。")
		return PullResult{State: "merged", Message: "已自动合并组员的改动，两边的内容都保留了。"}
	}
	files, e := s.conflictFiles(p, u)
	if e != nil || len(files) == 0 {
		return PullResult{State: "blocked", Message: "合并没完成，请从历史版本核对后再试，或联系仓库管理员。"}
	}
	return PullResult{State: "conflict", Message: "有几处你和组员改了同一个地方，需要你选一下保留哪个版本。", Conflicts: files}
}

func (s *Service) conflictFiles(p string, u User) ([]string, error) {
	b, e := s.git(p, u, "", "diff", "--name-only", "--diff-filter=U", "-z")
	if e != nil || len(b) == 0 {
		return nil, e
	}
	return strings.Split(strings.TrimSuffix(string(b), "\x00"), "\x00"), nil
}

// ResolveConflict 处理一个冲突文件：mine 保留我的，theirs 用组员的，both 两段都留。
func (s *Service) ResolveConflict(dir, file, choice string) error {
	u, _, e := s.begin(false)
	if e != nil {
		return e
	}
	defer s.done()
	p, e := s.checkedWorkRepo(dir)
	if e != nil {
		return e
	}
	if !s.midMerge(p, u) {
		return errors.New("当前没有待完成的合并，请重新点「下载最新版本」")
	}
	if !filepath.IsLocal(file) {
		return errors.New("这个文件不在冲突清单里，请刷新后重试")
	}
	entries, e := s.git(p, u, "", "--literal-pathspecs", "ls-files", "--unmerged", "-z", "--", file)
	if e != nil {
		return e
	}
	var mine, theirs bool
	for _, entry := range strings.Split(string(entries), "\x00") {
		info, name, _ := strings.Cut(entry, "\t")
		if name == file {
			mine = mine || strings.HasSuffix(info, " 2")
			theirs = theirs || strings.HasSuffix(info, " 3")
		}
	}
	if !mine && !theirs {
		return errors.New("这个文件不在冲突清单里，请刷新后重试")
	}
	// 一侧删除文件时，同时保留意味着采用另一侧仍存在的文件内容。
	if choice == "both" && mine != theirs {
		choice = "mine"
		if theirs {
			choice = "theirs"
		}
	}
	switch choice {
	case "mine", "theirs":
		side, exists := "--ours", mine
		if choice == "theirs" {
			side, exists = "--theirs", theirs
		}
		if !exists {
			_, e = s.gitLogged(p, u, "", "git rm｜将选定的删除操作标为已解决", "--literal-pathspecs", "rm", "-f", "--", file)
			return e
		}
		if _, e = s.gitLogged(p, u, "", "git checkout｜应用选定的文件版本", "--literal-pathspecs", "checkout", side, "--", file); e != nil {
			return e
		}
	case "both":
		if e = keepBothSides(filepath.Join(p, file)); e != nil {
			return e
		}
	default:
		return errors.New("请选择：保留我的、用组员的，或两个都要")
	}
	_, e = s.gitLogged(p, u, "", "git add｜将文件冲突标为已解决", "--literal-pathspecs", "add", "--", file)
	return e
}

// keepBothSides 剥掉行首冲突标记，把两侧内容都留下，学生再自己删改。
func keepBothSides(path string) error {
	unsupported := errors.New("这个文件无法把两侧内容合在一起，请选择「保留我的」或「用组员的」")
	info, e := os.Lstat(path)
	if e != nil || !info.Mode().IsRegular() {
		return unsupported
	}
	b, e := os.ReadFile(path)
	if e != nil {
		return errors.New("无法读取冲突文件")
	}
	if bytes.IndexByte(b, 0) >= 0 || !utf8.Valid(b) {
		return unsupported
	}
	const (
		outside = iota
		localContent
		incomingContent
	)
	state, found := outside, false
	lines := strings.Split(string(b), "\n")
	kept := make([]string, 0, len(lines))
	for _, line := range lines {
		marker := strings.TrimSuffix(line, "\r")
		switch {
		case strings.HasPrefix(marker, "<<<<<<< "):
			if state != outside {
				return unsupported
			}
			state = localContent
		case state != outside && marker == "=======":
			if state != localContent {
				return unsupported
			}
			state = incomingContent
		case strings.HasPrefix(marker, ">>>>>>> "):
			if state != incomingContent {
				return unsupported
			}
			state, found = outside, true
		case state != outside && strings.HasPrefix(marker, "||||||| "):
			return unsupported
		default:
			kept = append(kept, line)
		}
	}
	if !found || state != outside {
		return unsupported
	}
	return os.WriteFile(path, []byte(strings.Join(kept, "\n")), 0600)
}

// FinishMerge 在全部冲突解决后完成合并提交。
func (s *Service) FinishMerge(dir string) error {
	u, _, e := s.begin(false)
	if e != nil {
		return e
	}
	defer s.done()
	p, e := s.checkedWorkRepo(dir)
	if e != nil {
		return e
	}
	if !s.midMerge(p, u) {
		return errors.New("当前没有待完成的合并，请重新点「下载最新版本」")
	}
	files, e := s.conflictFiles(p, u)
	if e != nil {
		return e
	}
	if len(files) > 0 {
		return errors.New("还有没选好的文件：" + strings.Join(files, "、") + "。请先逐个选好保留哪个版本")
	}
	if _, e = s.gitLogged(p, u, "", "git commit｜保存解决冲突后的合并版本", append(identArgs(u), "commit", "--no-edit")...); e != nil {
		return errors.New("合并还没开始或已结束，请重新点「下载最新版本」")
	}
	s.log("合并完成，两边的改动都保留了。")
	return nil
}

// identArgs 注入提交身份：全局配置被 gitEnv 屏蔽，Windows 上自动探测会失败。
func identArgs(u User) []string {
	return []string{"-c", "user.name=" + u.Login, "-c", "user.email=" + userEmail(u)}
}

func userEmail(u User) string {
	return fmt.Sprintf("gitee-%d@users.noreply.invalid", u.ID)
}
