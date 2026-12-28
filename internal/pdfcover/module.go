//go:build !packedpdf

package pdfcover

import (
	"github.com/klippa-app/go-pdfium"
	"github.com/klippa-app/go-pdfium/webassembly"
)

func initPool(config webassembly.Config) (pdfium.Pool, error) {
	return webassembly.Init(config)
}
