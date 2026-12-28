//go:build packedpdf

package pdfcover

import (
	"bytes"
	"compress/gzip"
	_ "embed"
	"io"
	"sync"

	"github.com/klippa-app/go-pdfium"
	"github.com/klippa-app/go-pdfium/webassembly"
)

// The desktop packager supplies the pinned module via a temporary Go overlay.
// InitWithWASM lets the linker leave out PDFium's uncompressed default.
//
//go:embed pdfium.wasm.gz
var packedModule []byte

var unpackModule = sync.OnceValues(func() ([]byte, error) {
	r, err := gzip.NewReader(bytes.NewReader(packedModule))
	if err != nil {
		return nil, err
	}
	defer r.Close()
	return io.ReadAll(r)
})

func initPool(config webassembly.Config) (pdfium.Pool, error) {
	module, err := unpackModule()
	if err != nil {
		return nil, err
	}
	config.WASM = module
	return webassembly.InitWithWASM(config)
}
