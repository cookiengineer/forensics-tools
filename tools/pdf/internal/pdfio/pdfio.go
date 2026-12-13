package pdfio

import (
	"bytes"
	"context"
	"fmt"

	"github.com/pdfcpu/pdfcpu/pkg/api"
	pdfmodel "github.com/pdfcpu/pdfcpu/pkg/pdfcpu/model"

	"pdf/internal/core"
)

// NewConfiguration returns a pdfcpu configuration for unredaction.
func NewConfiguration(opts core.Options) *pdfmodel.Configuration {
	conf := pdfmodel.NewStatelessConfiguration()
	conf.ValidationMode = pdfmodel.ValidationRelaxed
	conf.UserPW = opts.Password
	return conf
}

// Open reads and validates a PDF. If validation fails, it falls back to a
// permissive read and derives the page count from the catalog.
func Open(ctx context.Context, raw []byte, opts core.Options) (*pdfmodel.Context, error) {
	conf := NewConfiguration(opts)
	pdfCtx, err := api.ReadAndValidate(ctx, bytes.NewReader(raw), conf)
	if err == nil {
		return pdfCtx, nil
	}

	// Forensic samples are not always spec compliant.
	conf = NewConfiguration(opts)
	pdfCtx, readErr := api.ReadContext(ctx, bytes.NewReader(raw), conf)
	if readErr != nil {
		return nil, fmt.Errorf("read PDF: %w (validation: %v)", readErr, err)
	}
	if pdfCtx.PageCount == 0 {
		pdfCtx.PageCount = catalogPageCount(pdfCtx)
	}
	if pdfCtx.PageCount == 0 {
		return nil, fmt.Errorf("read PDF: validation: %w", err)
	}
	return pdfCtx, nil
}

func catalogPageCount(pdfCtx *pdfmodel.Context) int {
	catalog, err := pdfCtx.Catalog()
	if err != nil || catalog == nil {
		return 0
	}
	o, found := catalog.Find("Pages")
	if !found {
		return 0
	}
	pages, err := pdfCtx.DereferenceDict(o)
	if err != nil || pages == nil {
		return 0
	}
	if n := pages.IntEntry("Count"); n != nil && *n > 0 {
		return *n
	}
	return 0
}
