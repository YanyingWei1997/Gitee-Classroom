package main

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"sync"
)

// PairedRepo 记录一个已取回本机的项目仓库。
type PairedRepo struct {
	Name       string `json:"name"`        // 仓库名（slug）
	Kind       string `json:"kind"`        // "personal" | "group"
	Path       string `json:"path"`        // 本机项目文件夹绝对路径
	LastUpload string `json:"last_upload"` // RFC3339，可空
}

// sessionState 只保证本次会话内有效；机房重启后随系统还原消失。
type sessionState struct {
	Token string       `json:"token"`
	User  User         `json:"user"`
	Group GroupInfo    `json:"group"`
	Repos []PairedRepo `json:"repos"`
}

type sessionStore struct {
	path   string
	mu     sync.Mutex
	memory sessionState
}

func defaultStorePath() string {
	dir, err := os.UserConfigDir()
	if err != nil || !filepath.IsAbs(dir) {
		return ""
	}
	return filepath.Join(dir, "gitee-classroom", "session.json")
}

func newSessionStore(path string) *sessionStore { return &sessionStore{path: path} }

// Load 读取状态；文件不存在或损坏时返回零值。
func (st *sessionStore) Load() sessionState {
	if st.path == "" {
		st.mu.Lock()
		defer st.mu.Unlock()
		s := st.memory
		s.Repos = slices.Clone(s.Repos)
		return s
	}
	b, err := os.ReadFile(st.path)
	if err != nil {
		return sessionState{}
	}
	var s sessionState
	if json.Unmarshal(b, &s) != nil {
		return sessionState{}
	}
	return s
}

// Save 在用户目录内独占创建临时文件，再原子替换会话文件。
func (st *sessionStore) Save(s sessionState) error {
	if st.path == "" {
		st.mu.Lock()
		defer st.mu.Unlock()
		s.Repos = slices.Clone(s.Repos)
		st.memory = s
		return nil
	}
	dir := filepath.Dir(st.path)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, ".gitee-session-*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	writeErr := json.NewEncoder(f).Encode(s)
	closeErr := f.Close()
	if err := errors.Join(writeErr, closeErr); err != nil {
		return err
	}
	return os.Rename(f.Name(), st.path)
}

// Clear 删除状态；文件本就不存在不算错误。
func (st *sessionStore) Clear() error {
	if st.path == "" {
		return st.Save(sessionState{})
	}
	err := os.Remove(st.path)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}
