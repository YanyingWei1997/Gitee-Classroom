//go:build !offline_bundle

package main

import "io/fs"

func windowsPayload() fs.FS { return nil }
