package annotation

import (
	pdfmodel "github.com/pdfcpu/pdfcpu/pkg/pdfcpu/model"
	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu/types"

	"pdf/internal/core"
)

// Remove deletes redaction annotations from a page dictionary.
func Remove(xr *pdfmodel.XRefTable, pageDict types.Dict, opts core.Options) (int, error) {
	o, found := pageDict.Find("Annots")
	if !found {
		return 0, nil
	}

	annots, err := xr.DereferenceArray(o)
	if err != nil {
		return 0, err
	}
	if len(annots) == 0 {
		return 0, nil
	}

	kept := make(types.Array, 0, len(annots))
	removed := 0

	for _, item := range annots {
		d, err := xr.DereferenceDict(item)
		if err != nil || d == nil {
			kept = append(kept, item)
			continue
		}

		subtype := d.NameEntry("Subtype")
		if subtype == nil {
			kept = append(kept, item)
			continue
		}

		remove := false
		switch *subtype {
		case "Redact":
			remove = true
		case "Square", "Highlight", "Ink":
			remove = annotationDark(xr, d, opts.DarkThreshold)
		}

		if remove {
			removed++
			continue
		}
		kept = append(kept, item)
	}

	if removed > 0 {
		if len(kept) == 0 {
			pageDict.Delete("Annots")
		} else {
			pageDict.Update("Annots", kept)
		}
	}

	return removed, nil
}

func annotationDark(xr *pdfmodel.XRefTable, d types.Dict, threshold float64) bool {
	for _, key := range []string{"IC", "C"} {
		o, found := d.Find(key)
		if !found {
			continue
		}
		arr, err := xr.DereferenceArray(o)
		if err != nil || len(arr) == 0 {
			continue
		}

		vals := make([]float64, 0, len(arr))
		ok := true
		for _, v := range arr {
			f, err := xr.DereferenceNumber(v)
			if err != nil {
				ok = false
				break
			}
			vals = append(vals, f)
		}
		if !ok {
			continue
		}

		if darkComponents(vals, threshold) {
			return true
		}
	}
	return false
}

func darkComponents(vals []float64, threshold float64) bool {
	switch len(vals) {
	case 1:
		return vals[0] < threshold
	case 3:
		return core.MaxFloat(vals[0], vals[1], vals[2]) < threshold
	case 4:
		r, g, b := core.CMYKToRGB(vals[0], vals[1], vals[2], vals[3])
		return core.MaxFloat(r, g, b) < threshold
	default:
		return false
	}
}
