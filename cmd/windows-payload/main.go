package main

import (
	"encoding/json"
	"log"
	"os"
	"path/filepath"

	"classroom.local/gitee/internal/winpayload"
)

func main() {
	if len(os.Args) != 3 {
		log.Fatal("用法：windows-payload <MinGit.zip> <WebView2Installer.exe>")
	}
	root, err := os.Getwd()
	if err != nil {
		log.Fatal(err)
	}
	overlay := struct{ Replace map[string]string }{Replace: make(map[string]string)}
	for i, p := range []winpayload.Package{winpayload.Git(), winpayload.WebView2()} {
		path, err := filepath.Abs(os.Args[i+1])
		if err != nil {
			log.Fatal(err)
		}
		if err := winpayload.Verify(path, p); err != nil {
			log.Fatalf("校验 %s 失败：%v", p.Name, err)
		}
		overlay.Replace[filepath.Join(root, "app", p.Name)] = path
	}
	if err := json.NewEncoder(os.Stdout).Encode(overlay); err != nil {
		log.Fatal(err)
	}
}
