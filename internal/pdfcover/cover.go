// Package pdfcover renders covers and reads PDF text without an external viewer.
package pdfcover

import (
	"bytes"
	"context"
	"fmt"
	"image"
	"image/draw"
	"image/jpeg"
	"io"
	"math"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/klippa-app/go-pdfium"
	"github.com/klippa-app/go-pdfium/references"
	"github.com/klippa-app/go-pdfium/requests"
	"github.com/klippa-app/go-pdfium/webassembly"
	"github.com/tetratelabs/wazero"
)

// Share the compiled renderer, never a document. The cache contains code only.
// A read-only home directory is fine, in which case we use the in-memory cache.
var runtimeConfig = sync.OnceValue(func() wazero.RuntimeConfig {
	var cache wazero.CompilationCache
	if home, err := os.UserCacheDir(); err == nil {
		cache, _ = wazero.NewCompilationCacheWithDir(filepath.Join(home, "booksing", "pdfium"))
	}
	if cache == nil {
		cache = wazero.NewCompilationCache()
	}
	return wazero.NewRuntimeConfig().WithCompilationCache(cache).
		WithMemoryLimitPages(2048).WithCloseOnContextDone(true)
})

type renderer struct {
	pdfium.Pool
	ctx    context.Context
	cancel context.CancelFunc
}

// Keep two compiled runtimes. Each owns at most one 128 MiB instance, with
// a separate cancellation context so a timeout affects only that document.
var slots = func() chan *renderer {
	c := make(chan *renderer, 2)
	c <- nil
	c <- nil
	return c
}()

var compile sync.Mutex

func newRenderer() (*renderer, error) {
	// Serialize module loading so concurrent first calls only compile once.
	compile.Lock()
	defer compile.Unlock()
	ctx, cancel := context.WithCancel(context.Background())
	pool, err := initPool(webassembly.Config{
		Context: ctx, RuntimeConfig: runtimeConfig(), MaxTotal: 1,
		FSConfig: wazero.NewFSConfig(), Stdout: io.Discard, Stderr: io.Discard,
	})
	if err != nil {
		cancel()
		return nil, err
	}
	return &renderer{pool, ctx, cancel}, nil
}

// FirstPage returns a JPEG fitted to a 480 × 640 box. PDFium reads requested
// ranges from a private cursor. The module has no host filesystem mounts.
func FirstPage(r io.ReaderAt, size int64) ([]byte, error) {
	return withDocument(r, size, func(instance pdfium.Pdfium, doc references.FPDF_DOCUMENT, _ *time.Timer) ([]byte, error) {
		return renderThumbnail(instance, doc, 85)
	})
}

func withDocument[T any](r io.ReaderAt, size int64, use func(pdfium.Pdfium, references.FPDF_DOCUMENT, *time.Timer) (T, error)) (zero T, err error) {
	if size <= 0 || size > math.MaxUint32 {
		return zero, fmt.Errorf("unsupported PDF size")
	}
	engine := <-slots
	defer func() { slots <- engine }()
	if engine == nil {
		var err error
		engine, err = newRenderer()
		if err != nil {
			return zero, err
		}
	}
	timer := time.AfterFunc(20*time.Second, engine.cancel)
	defer func() {
		if !timer.Stop() || engine.ctx.Err() != nil {
			engine.Close()
			engine = nil
		}
	}()
	instance, err := engine.GetInstance(20 * time.Second)
	if err != nil {
		return zero, err
	}
	defer instance.Close()
	doc, err := instance.OpenDocument(&requests.OpenDocument{
		FileReader: io.NewSectionReader(r, 0, size), FileReaderSize: size,
	})
	if err != nil {
		return zero, err
	}
	return use(instance, doc.Document, timer)
}

func renderThumbnail(instance pdfium.Pdfium, doc references.FPDF_DOCUMENT, quality int) ([]byte, error) {
	page, err := instance.RenderPageInPixels(&requests.RenderPageInPixels{
		Page:  requests.Page{ByIndex: &requests.PageByIndex{Document: doc, Index: 0}},
		Width: 480, Height: 640,
	})
	if err != nil {
		return nil, err
	}
	defer page.Cleanup()

	// JPEG has no alpha channel. Composite transparent document areas on paper.
	src := page.Result.RenderedImage
	dst := image.NewRGBA(src.Bounds())
	draw.Draw(dst, dst.Bounds(), image.White, image.Point{}, draw.Src)
	draw.Draw(dst, dst.Bounds(), src, src.Bounds().Min, draw.Over)
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, dst, &jpeg.Options{Quality: quality}); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}
