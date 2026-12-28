//go:build !windows

package main

import (
	"embed"
	"os/exec"
)

//go:embed ocr/linux
var ocrAssets embed.FS

func configureOCR(*exec.Cmd) {}
