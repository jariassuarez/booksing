package pdfcover

import (
	"context"
	"fmt"
	"image"
	"io"
	"strings"
	"time"

	"github.com/klippa-app/go-pdfium"
	"github.com/klippa-app/go-pdfium/references"
	"github.com/klippa-app/go-pdfium/requests"
	"golang.org/x/text/unicode/norm"
)

type OCR func(image.Image) (string, error)

// Extract opens one document for both the thumbnail and text. A failed
// thumbnail does not prevent indexing the rest of the document.
func Extract(r io.ReaderAt, size int64, cover bool, pages int, ocr OCR) (jpeg []byte, text []string, err error) {
	return ExtractContext(context.Background(), r, size, cover, pages, ocr)
}

func ExtractContext(ctx context.Context, r io.ReaderAt, size int64, cover bool, pages int, ocr OCR) (jpeg []byte, text []string, err error) {
	return ExtractProgress(ctx, r, size, cover, pages, ocr, nil)
}

// ExtractProgress reports the physical page before potentially slow local OCR.
func ExtractProgress(ctx context.Context, r io.ReaderAt, size int64, cover bool, pages int, ocr OCR, report func(int, int, bool)) (jpeg []byte, text []string, err error) {
	text, err = withDocument(r, size, func(instance pdfium.Pdfium, doc references.FPDF_DOCUMENT, timer *time.Timer) ([]string, error) {
		if cover {
			jpeg, _ = renderThumbnail(instance, doc, 78)
		}
		const maxText = 32 << 20
		const maxPages = 20000
		var first error
		var total int
		text := make([]string, min(pages, maxPages))
		for i := range text {
			if err := ctx.Err(); err != nil {
				return text, err
			}
			if !timer.Reset(20 * time.Second) {
				return text, fmt.Errorf("PDF text extraction timed out")
			}
			page := requests.Page{ByIndex: &requests.PageByIndex{Document: doc, Index: i}}
			value, err := pageText(instance, page)
			if err == nil && strings.TrimSpace(value) == "" && ocr != nil {
				if report != nil {
					report(i, len(text), true)
				}
				value, err = recognizePage(instance, page, timer, ocr)
			}
			if report != nil {
				report(i+1, len(text), false)
			}
			if err != nil {
				if first == nil {
					first = err
				}
				continue
			}
			value = norm.NFC.String(strings.Join(strings.Fields(value), " "))
			total += len(value)
			if total > maxText {
				return text, fmt.Errorf("PDF text exceeds limit")
			}
			text[i] = value
		}
		if pages > maxPages {
			return text, fmt.Errorf("PDF exceeds page limit")
		}
		return text, first
	})
	return jpeg, text, err
}

func pageText(instance pdfium.Pdfium, page requests.Page) (string, error) {
	loaded, err := instance.FPDFText_LoadPage(&requests.FPDFText_LoadPage{Page: page})
	if err != nil {
		return "", err
	}
	defer instance.FPDFText_ClosePage(&requests.FPDFText_ClosePage{TextPage: loaded.TextPage})
	count, err := instance.FPDFText_CountChars(&requests.FPDFText_CountChars{TextPage: loaded.TextPage})
	if err != nil || count.Count == 0 {
		return "", err
	}
	if count.Count < 0 || count.Count > 512<<10 {
		return "", fmt.Errorf("invalid PDF text size")
	}
	result, err := instance.FPDFText_GetText(&requests.FPDFText_GetText{TextPage: loaded.TextPage, Count: count.Count})
	if err != nil {
		return "", err
	}
	return strings.Trim(result.Text, "\x00"), nil
}

func recognizePage(instance pdfium.Pdfium, page requests.Page, timer *time.Timer, ocr OCR) (string, error) {
	rendered, err := instance.RenderPageInPixels(&requests.RenderPageInPixels{
		Page: page, Width: 2000, Height: 2400, ImageFormat: requests.RenderImageFormatGrayscale,
	})
	if err != nil {
		return "", err
	}
	defer rendered.Cleanup()
	// The external recognizer has its own deadline. Allow for image encoding.
	if !timer.Reset(time.Minute) {
		return "", fmt.Errorf("PDF page rendering timed out")
	}
	return ocr(rendered.Result.RenderedImage)
}
