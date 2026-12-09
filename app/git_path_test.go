package main

import "testing"

func TestGitPathValue(t *testing.T) {
	const directory = `C:\Users\Student\App Data\Git\cmd`
	tests := []struct {
		name, raw string
		entries   []string
		want      string
	}{
		{"first entry", "", nil, directory},
		{"keep original entries and variable references", `%LOCALAPPDATA%\Tools;D:\Python;`, []string{`C:\Users\Student\App Data\Tools`, `D:\Python`}, directory + `;%LOCALAPPDATA%\Tools;D:\Python;`},
		{"same directory with different case and separators", `D:\Tools;"c:/users/student/app data/git/cmd/"`, []string{`D:\Tools`, "c:/users/student/app data/git/cmd/"}, `D:\Tools;"c:/users/student/app data/git/cmd/"`},
		{"directory already present through expansion", `D:\Tools;%LOCALAPPDATA%\Git\cmd`, []string{`D:\Tools`, directory}, `D:\Tools;%LOCALAPPDATA%\Git\cmd`},
		{"different directory with the same prefix", directory + "-old", []string{directory + "-old"}, directory + ";" + directory + "-old"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := gitPathValue(tt.raw, tt.entries, directory)
			if err != nil || got != tt.want {
				t.Fatalf("gitPathValue = %q, %v; want %q", got, err, tt.want)
			}
		})
	}
}

func TestGitProcessPathValuePrioritizesWorkingGit(t *testing.T) {
	const directory = `C:\Users\Student\App Data\Git\cmd`
	const oldPath = `C:\Old Git\cmd;"D:\Tools;Lab";"c:/users/student/app data/git/cmd/";C:\Windows\System32;`
	const want = directory + `;C:\Old Git\cmd;"D:\Tools;Lab";C:\Windows\System32;`

	path := oldPath
	for range 2 {
		updated, err := gitProcessPathValue(path, directory)
		if err != nil || updated != want {
			t.Fatalf("gitProcessPathValue = %q, %v; want %q", updated, err, want)
		}
		path = updated
	}
}

func TestGitPathValueRejectsPathDelimiterInDirectory(t *testing.T) {
	if _, err := gitPathValue("", nil, `C:\Git;2026\cmd`); err == nil {
		t.Fatal("accepted a Git directory that would be split into two PATH entries")
	}
}
