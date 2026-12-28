package main

import (
	"embed"
	"os/exec"
	"syscall"
)

//go:embed ocr/windows
var ocrAssets embed.FS

func configureOCR(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
}
