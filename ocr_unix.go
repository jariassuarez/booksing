//go:build !windows

package main

import "os/exec"

func configureOCR(*exec.Cmd) {}
