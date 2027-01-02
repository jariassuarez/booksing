package catalog

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/png"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"

	"github.com/jariassuarez/booksing/v12/internal/pdfcover"
	"github.com/jariassuarez/booksing/v12/internal/process"
)

// Deliver one page through stdin. No PDF path or rendered image is written
// to an OCR workspace, and the original file is never passed to Tesseract.
func localOCR(ctx context.Context, lang Language) (pdfcover.OCR, string, error) {
	path, err := exec.LookPath("tesseract")
	if err != nil && runtime.GOOS == "windows" {
		if dir := os.Getenv("ProgramFiles"); filepath.IsAbs(dir) {
			path, err = exec.LookPath(filepath.Join(dir, "Tesseract-OCR", "tesseract.exe"))
		}
	}
	if err != nil {
		return nil, "", errors.New(lang.Text("Instala Tesseract para usar el OCR local o desactiva el OCR.", "Install Tesseract to use local OCR or turn OCR off."))
	}
	out, err := runTesseract(ctx, path, nil, "--list-langs")
	if err != nil {
		return nil, "", errors.New(lang.Text("No se pudo iniciar Tesseract.", "Could not start Tesseract."))
	}
	available := strings.Fields(out)
	var models []string
	for _, model := range []string{lang.Text("spa", "eng"), lang.Text("eng", "spa")} {
		if slices.Contains(available, model) {
			models = append(models, model)
		}
	}
	if len(models) == 0 {
		return nil, "", errors.New(lang.Text("Instala el idioma spa o eng de Tesseract.", "Install the spa or eng language data for Tesseract."))
	}
	languages := strings.Join(models, "+")
	return func(img image.Image) (string, error) {
		var buf bytes.Buffer
		encoder := png.Encoder{CompressionLevel: png.BestSpeed}
		if err := encoder.Encode(&buf, img); err != nil {
			return "", err
		}
		return runTesseract(ctx, path, buf.Bytes(), "stdin", "stdout", "-l", languages, "--dpi", "200")
	}, languages, nil
}

func runTesseract(parent context.Context, path string, input []byte, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(parent, 45*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, path, args...)
	cmd.Stdin = bytes.NewReader(input)
	cmd.Env = append(os.Environ(), "OMP_THREAD_LIMIT=1")
	cmd.WaitDelay = 2 * time.Second
	process.HideWindow(cmd)
	var result ocrOutput
	cmd.Stdout = &result
	if err := cmd.Run(); err != nil {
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
