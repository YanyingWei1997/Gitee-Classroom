//go:build !windows

package main

import "os/exec"

func quietChild(cmd *exec.Cmd) {}
