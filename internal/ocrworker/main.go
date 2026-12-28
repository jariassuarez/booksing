// Command ocrworker runs RapidOCR in its own process. Its working directory
// contains only the bundled models and runtime. It never needs a book path.
package main

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"

	"github.com/chennqqi/go-rapidocr/pkg/rapidocr"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run() error {
	lib := "libRapidOcrOnnx.so"
	if runtime.GOOS == "windows" {
		lib = "libRapidOcrOnnx.dll"
	}
	path, err := filepath.Abs(lib)
	if err != nil {
		return err
	}
	engine, err := rapidocr.NewPureGo(&rapidocr.Config{
		LibraryPath: path, NumThreads: 2,
		DetModel: "ch_PP-OCRv5_det_mobile.onnx",
		ClsModel: "ch_ppocr_mobile_v2.0_cls_mobile.onnx",
		RecModel: "latin_PP-OCRv5_rec_mobile.onnx",
		KeysFile: "ppocrv5_latin_dict.txt",
	})
	if err != nil {
		return err
	}
	defer engine.Close()
	if len(os.Args) > 1 && os.Args[1] == "--check" {
		return nil
	}
	data, err := io.ReadAll(io.LimitReader(os.Stdin, 24<<20))
	if err != nil {
		return err
	}
	result, err := engine.DetectBytes(context.Background(), data, &rapidocr.Param{
		Padding: 50, MaxSideLen: 1536, BoxScoreThresh: 0.6, BoxThresh: 0.3,
		UnClipRatio: 1.6, DoAngle: true, MostAngle: true,
	})
	if err != nil {
		return err
	}
	_, err = io.WriteString(os.Stdout, result.String())
	return err
}
