package main

import (
	"archive/zip"
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	"image/png"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/jariassuarez/booksing/v12/internal/pdfcover"
)

// Include the model and pipeline revision in the cache key. Existing text-only
// indexes remain usable when the user turns OCR back off.
const ocrMode = "ocr-rapid-v5-latin-1"
const ocrBundle = "ocr/" + runtime.GOOS + "/bundle.zip"

//go:generate sh bin/prepare-ocr.sh

// Extract only the embedded platform bundle, in a private directory for this
// generation. No lookup on PATH, network access or image files are needed.
func localOCR(lang uiLanguage) (pdfcover.OCR, func(), error) {
	file, err := ocrAssets.Open(ocrBundle)
	if err != nil {
		return nil, nil, errors.New(lang.text("Esta compilación no incluye RapidOCR. Usa el paquete de escritorio o desactiva el OCR.", "This build lacks RapidOCR. Use the desktop package or turn OCR off."))
	}
	defer file.Close()
	if runtime.GOARCH != "amd64" {
		return nil, nil, errors.New(lang.text("RapidOCR requiere x86-64.", "RapidOCR requires x86-64."))
	}
	info, err := file.Stat()
	if err != nil {
		return nil, nil, err
	}
	archive, err := zip.NewReader(file.(io.ReaderAt), info.Size())
	if err != nil {
		return nil, nil, err
	}
	dir, err := os.MkdirTemp("", "booksing-ocr-*")
	if err != nil {
		return nil, nil, err
	}
	cleanup := func() { os.RemoveAll(dir) }
	if err := os.CopyFS(dir, archive); err != nil {
		cleanup()
		return nil, nil, err
	}
	path := filepath.Join(dir, "ocrworker")
	if runtime.GOOS == "windows" {
		path += ".exe"
	}
	if _, err := runOCR(path, nil, "--check"); err != nil {
		cleanup()
		return nil, nil, fmt.Errorf("%s: %w", lang.text("No se pudo iniciar RapidOCR", "Could not start RapidOCR"), err)
	}
	return func(img image.Image) (string, error) {
		var buf bytes.Buffer
		if err := png.Encode(&buf, img); err != nil {
			return "", err
		}
		return runOCR(path, buf.Bytes())
	}, cleanup, nil
}

// Isolate each native inference so a timeout or crash affects one page only.
// The existing PDF renderer pool limits concurrent workers to two.
func runOCR(path string, input []byte, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, path, args...)
	cmd.Dir = filepath.Dir(path)
	cmd.Stdin = bytes.NewReader(input)
	cmd.WaitDelay = 2 * time.Second
	configureOCR(cmd)
	var result, diagnostic ocrOutput
	cmd.Stdout, cmd.Stderr = &result, &diagnostic
	if err := cmd.Run(); err != nil {
		if diagnostic.Len() > 0 {
			return "", fmt.Errorf("%w: %s", err, strings.TrimSpace(diagnostic.String()))
		}
		return "", err
	}
	return result.String(), nil
}

type ocrOutput struct{ strings.Builder }

func (w *ocrOutput) Write(p []byte) (int, error) {
	if w.Len()+len(p) > 1<<20 {
		return 0, errors.New("OCR result exceeds text limit")
	}
	return w.Builder.Write(p)
}
