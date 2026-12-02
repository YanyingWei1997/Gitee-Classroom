//go:build offline_bundle

package main

import (
	"embed"
	"io/fs"
)

//go:embed MinGit-2.56.1.2-64-bit.zip MicrosoftEdgeWebView2RuntimeInstallerX64.exe
var bundledDependencies embed.FS

func windowsPayload() fs.FS { return bundledDependencies }
