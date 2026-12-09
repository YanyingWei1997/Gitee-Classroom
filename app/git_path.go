package main

import (
	"errors"
	"strings"
)

// gitPathValue 比较展开后的路径，写回时保留原始变量引用和条目顺序。
func gitPathValue(rawPath string, entries []string, directory string) (string, error) {
	if directory == "" || strings.ContainsAny(directory, ";\x00") {
		return "", errors.New("Git 目录无法作为单个 PATH 条目")
	}
	target := normalizeGitPath(directory)
	for _, entry := range entries {
		if strings.EqualFold(normalizeGitPath(entry), target) {
			return rawPath, nil
		}
	}
	if rawPath == "" {
		return directory, nil
	}
	return directory + ";" + rawPath, nil
}

func normalizeGitPath(entry string) string {
	return strings.TrimRight(strings.ReplaceAll(strings.TrimSpace(entry), "/", `\`), `\`)
}

// gitProcessPathValue 优先使用自检通过的 Git，保留其余 PATH 条目的原始写法。
func gitProcessPathValue(rawPath, directory string) (string, error) {
	first, err := gitPathValue("", nil, directory)
	if err != nil || rawPath == "" {
		return first, err
	}
	entries := []string{first}
	target := normalizeGitPath(directory)
	keep := func(rawEntry string) {
		entry := strings.ReplaceAll(rawEntry, `"`, "")
		if !strings.EqualFold(normalizeGitPath(entry), target) {
			entries = append(entries, rawEntry)
		}
	}
	start, quoted := 0, false
	for i, char := range rawPath {
		if char == '"' {
			quoted = !quoted
		}
		if char == ';' && !quoted {
			keep(rawPath[start:i])
			start = i + 1
		}
	}
	keep(rawPath[start:])
	return strings.Join(entries, ";"), nil
}
