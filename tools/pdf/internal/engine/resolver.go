package engine

import (
	"context"
	"fmt"

	pdfmodel "github.com/pdfcpu/pdfcpu/pkg/pdfcpu/model"
	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu/types"

	"pdf/internal/content"
	"pdf/internal/core"
	"pdf/internal/image"
)

type resourceResolver struct {
	pdfCtx    *pdfmodel.Context
	xr        *pdfmodel.XRefTable
	ctx       context.Context
	opts      core.Options
	stats     *core.Stats
	resources types.Dict
	images    map[int]bool
	checked   map[int]bool
	forms     map[int]bool
}

var _ content.XObjectResolver = (*resourceResolver)(nil)

func newResourceResolver(pdfCtx *pdfmodel.Context, ctx context.Context, opts core.Options, stats *core.Stats) *resourceResolver {
	return &resourceResolver{
		pdfCtx:  pdfCtx,
		xr:      pdfCtx.XRefTable,
		ctx:     ctx,
		opts:    opts,
		stats:   stats,
		images:  map[int]bool{},
		checked: map[int]bool{},
		forms:   map[int]bool{},
	}
}

func (r *resourceResolver) forResources(resources types.Dict) *resourceResolver {
	clone := *r
	clone.resources = resources
	return &clone
}

func (r *resourceResolver) HandleDo(name string, ctm core.Matrix, qDepth, cmCount int) bool {
	sd, objNr, err := r.resolveXObject(name)
	if err != nil {
		r.warning("cannot resolve XObject /%s: %v", name, err)
		return false
	}
	if sd == nil {
		return false
	}

	subtype := sd.Subtype()
	if subtype == nil {
		return false
	}

	switch *subtype {
	case "Image":
		if r.opts.SkipImageOverlays {
			return false
		}
		width, height := image.PlacedSize(ctm)
		if width <= r.opts.MinSize || height <= r.opts.MinSize {
			return false
		}
		quiet := width > 300 || height > 300
		if !r.isDarkImage(sd, objNr, quiet) {
			return false
		}
		if qDepth == 0 && cmCount > 0 {
			r.warning("dark image overlay /%s is drawn without q/Q; left in place", name)
			return false
		}
		return true
	case "Form":
		if objNr > 0 {
			if r.forms[objNr] {
				return false
			}
			r.forms[objNr] = true
		}

		resources := r.resources
		if o, found := sd.Dict.Find("Resources"); found {
			if d, err := r.xr.DereferenceDict(o); err == nil && d != nil {
				resources = d
			}
		}

		if err := r.filterForm(sd, objNr, resources); err != nil {
			r.warning("cannot process form /%s: %v", name, err)
		}
		return false
	}

	return false
}

func (r *resourceResolver) resolveXObject(name string) (*types.StreamDict, int, error) {
	if r.resources == nil {
		return nil, 0, nil
	}

	o, found := r.resources.Find("XObject")
	if !found {
		return nil, 0, nil
	}

	xObjects, err := r.xr.DereferenceDict(o)
	if err != nil {
		return nil, 0, err
	}
	if xObjects == nil {
		return nil, 0, nil
	}

	o, found = xObjects.Find(name)
	if !found {
		return nil, 0, nil
	}

	objNr := 0
	if ir, ok := o.(types.IndirectRef); ok {
		objNr = ir.ObjectNumber.Value()
	}

	sd, _, err := r.xr.DereferenceStreamDict(o)
	if err != nil {
		return nil, objNr, err
	}
	return sd, objNr, nil
}

func (r *resourceResolver) filterForm(sd *types.StreamDict, objNr int, resources types.Dict) error {
	if objNr == 0 {
		return fmt.Errorf("direct form streams are not supported")
	}
	if err := sd.DecodeWithLimit(r.xr.Conf.DecodeLimit()); err != nil {
		return err
	}

	label := fmt.Sprintf("form obj#%d", objNr)
	child := r.forResources(resources)
	out, removed, err := content.Filter(sd.Content, r.opts, r.stats, label, child)
	if err != nil {
		return err
	}
	if removed == 0 {
		return nil
	}

	sd.Content = out
	if err := sd.Encode(); err != nil {
		return err
	}
	if entry, ok := r.xr.Find(objNr); ok {
		entry.Object = *sd
	}
	r.stats.Forms++
	return nil
}

func (r *resourceResolver) isDarkImage(sd *types.StreamDict, objNr int, quiet bool) bool {
	if objNr > 0 && r.checked[objNr] {
		return r.images[objNr]
	}

	dark := r.checkDarkImage(sd, objNr, quiet)
	if objNr > 0 {
		r.checked[objNr] = true
		r.images[objNr] = dark
	}
	return dark
}

func (r *resourceResolver) checkDarkImage(sd *types.StreamDict, objNr int, quiet bool) bool {
	if !sd.Image() {
		return false
	}
	if b := sd.BooleanEntry("ImageMask"); b != nil && *b {
		return false
	}
	if sd.HasEntry("SMask") || sd.HasEntry("Mask") {
		return false
	}

	img, err := image.Extract(r.ctx, r.pdfCtx, sd, objNr)
	if err != nil {
		if !quiet {
			r.warning("cannot extract image obj#%d: %v", objNr, err)
		}
		return false
	}

	return image.IsDark(img)
}

func (r *resourceResolver) warning(format string, args ...interface{}) {
	if r.stats != nil {
		r.stats.AddWarning(format, args...)
	}
}
