package classroom

import (
	"bytes"
	"embed"
	"io/fs"
	"net/http"
	"strings"
	"time"
)

const ReleaseNoticesPath = "/open-source-licenses.txt"

//go:embed LICENSE packaging/ThirdPartyNotices/*.txt
var releaseNotices embed.FS

func WithReleaseNotices(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != ReleaseNoticesPath {
			next.ServeHTTP(w, r)
			return
		}

		files, err := fs.Glob(releaseNotices, "packaging/ThirdPartyNotices/*.txt")
		if err != nil {
			http.Error(w, "无法读取开源许可", http.StatusInternalServerError)
			return
		}
		var text bytes.Buffer
		for _, name := range append([]string{"LICENSE"}, files...) {
			data, err := releaseNotices.ReadFile(name)
			if err != nil {
				http.Error(w, "无法读取开源许可", http.StatusInternalServerError)
				return
			}
			text.WriteString(strings.TrimPrefix(name, "packaging/") + "\n\n")
			text.Write(data)
			text.WriteString("\n\n")
		}

		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		http.ServeContent(w, r, ReleaseNoticesPath, time.Time{}, bytes.NewReader(text.Bytes()))
	})
}
