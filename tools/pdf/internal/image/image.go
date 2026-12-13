package image

import (
	"context"
	stdimage "image"
	stdcolor "image/color"
	_ "image/jpeg"
	_ "image/png"
	"math"

	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu"
	pdfmodel "github.com/pdfcpu/pdfcpu/pkg/pdfcpu/model"
	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu/types"

	"pdf/internal/core"
)

const darkLimit = 60

// Extract decodes an image XObject and returns its rendered image.
func Extract(ctx context.Context, pdfCtx *pdfmodel.Context, sd *types.StreamDict, objNr int) (stdimage.Image, error) {
	info, err := pdfcpu.ExtractImage(ctx, pdfCtx, sd, false, "", objNr, false)
	if err != nil {
		return nil, err
	}
	img, _, err := stdimage.Decode(info.Reader)
	if err != nil {
		return nil, err
	}
	return img, nil
}

// IsDark reports whether every sampled pixel is opaque and near-black.
func IsDark(img stdimage.Image) bool {
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	if w <= 0 || h <= 0 {
		return false
	}

	total := w * h
	step := 1
	if total > 100000 {
		step = int(math.Sqrt(float64(total)/100000)) + 1
	}

	for y := b.Min.Y; y < b.Max.Y; y += step {
		for x := b.Min.X; x < b.Max.X; x += step {
			c := stdcolor.NRGBAModel.Convert(img.At(x, y)).(stdcolor.NRGBA)
			if c.A < 250 {
				return false
			}
			if c.R > darkLimit || c.G > darkLimit || c.B > darkLimit {
				return false
			}
		}
	}
	return true
}

// PlacedSize returns the rendered width and height of the unit square under ctm.
func PlacedSize(ctm core.Matrix) (float64, float64) {
	var b core.BoundingBox
	for _, p := range []core.Point{
		{X: 0, Y: 0},
		{X: 1, Y: 0},
		{X: 0, Y: 1},
		{X: 1, Y: 1},
	} {
		x, y := ctm.Apply(p.X, p.Y)
		b.Add(core.Point{X: x, Y: y})
	}
	return b.Width(), b.Height()
}
