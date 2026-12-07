package main

import (
	"context"
	"os"
	"strings"
)

// CheckRemote 将本机保存的版本与码云默认分支比较。
func (s *Service) CheckRemote() map[string]string {
	s.mu.Lock()
	u, token := s.user, s.token
	if s.exitApproved || token == "" {
		s.mu.Unlock()
		return map[string]string{}
	}
	if s.cancelSync != nil {
		s.cancelSync()
	}
	ctx, cancel := context.WithCancel(context.Background())
	s.cancelSync = cancel
	repos := s.store.Load().Repos
	s.mu.Unlock()
	defer cancel()

	out := make(map[string]string, len(repos))
	reachable := false
	for _, r := range repos {
		if ctx.Err() != nil {
			return map[string]string{}
		}
		state := s.checkOneRemote(ctx, r, u, token)
		out[r.Kind+"/"+r.Name] = state
		reachable = reachable || state != "unknown"
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if ctx.Err() != nil {
		return map[string]string{}
	}
	s.cancelSync = nil
	if reachable {
		s.offline = false
	}
	return out
}

func (s *Service) checkOneRemote(ctx context.Context, r PairedRepo, u User, token string) string {
	const unknown = "unknown"
	if st, err := os.Lstat(r.Path); err != nil || !st.IsDir() {
		return unknown
	}
	if ok, err := s.inspectContext(ctx, r.Path); err != nil || !ok {
		return unknown
	}
	git := func(token string, args ...string) ([]byte, error) {
		return s.gitCommand(ctx, r.Path, u, token, nil, args...)
	}
	origin, err := git("", "config", "--local", "--get-all", "remote.origin.url")
	if err != nil {
		return unknown
	}
	remote := pairedSyncRemote(r, u, strings.TrimSpace(string(origin)))
	if remote == "" {
		return unknown
	}
	out, err := git("", "rev-parse", "--verify", "HEAD^{commit}")
	local := strings.TrimSpace(string(out))
	if err != nil || !reportSHA.MatchString(local) {
		return unknown
	}
	refs, err := git(token, "ls-remote", "--symref", "--", remote, "HEAD")
	branch, shared := sharedHead(refs)
	if err != nil || branch == "" || shared == "" {
		return unknown
	}
	if local == shared {
		return "uptodate"
	}
	shallow, err := git("", "rev-parse", "--is-shallow-repository")
	if err != nil || strings.TrimSpace(string(shallow)) != "false" {
		return "different"
	}
	if _, err := git("", "cat-file", "-e", shared+"^{commit}"); err != nil {
		if _, err := git("", "check-ref-format", branch); err != nil {
			return "different"
		}
		// Cache Git objects only. The explicit URL and empty refmap leave refs,
		// FETCH_HEAD, and the working tree alone, including during a foreground pull.
		if _, err := git(token, "fetch", "--no-write-fetch-head", "--no-auto-gc", "--no-tags", "--no-prune", "--refmap=", "--", remote, branch); err != nil {
			return unknown
		}
	}
	counts, err := git("", "rev-list", "--left-right", "--count", local+"..."+shared, "--")
	f := strings.Fields(string(counts))
	if err != nil || len(f) != 2 {
		return "different"
	}
	if f[1] == "0" {
		return "ahead"
	}
	if f[0] == "0" {
		return "behind"
	}
	return "diverged"
}

func pairedSyncRemote(r PairedRepo, u User, origin string) string {
	prefix := remoteBase + "/"
	if !strings.HasPrefix(strings.ToLower(origin), strings.ToLower(prefix)) {
		return ""
	}
	full := origin[len(prefix):]
	if strings.HasSuffix(strings.ToLower(full), ".git") {
		full = full[:len(full)-4]
	}
	owner, name, ok := repoParts(full)
	if !ok || !strings.EqualFold(r.Name, name) || (r.Kind != "group" && !strings.EqualFold(u.Login, owner)) {
		return ""
	}
	return remoteURL(User{Login: owner}, name)
}

func sharedHead(out []byte) (branch, sha string) {
	for line := range strings.Lines(string(out)) {
		fields := strings.Fields(line)
		switch {
		case len(fields) == 3 && fields[0] == "ref:" && fields[2] == "HEAD" && strings.HasPrefix(fields[1], "refs/heads/"):
			branch = fields[1]
		case len(fields) == 2 && fields[1] == "HEAD" && reportSHA.MatchString(fields[0]):
			sha = fields[0]
		}
	}
	return branch, sha
}
