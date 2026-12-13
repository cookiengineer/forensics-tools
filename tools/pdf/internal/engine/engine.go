package engine

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/pdfcpu/pdfcpu/pkg/api"
	pdfmodel "github.com/pdfcpu/pdfcpu/pkg/pdfcpu/model"
	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu/types"

	"pdf/internal/annotation"
	"pdf/internal/content"
	"pdf/internal/core"
	"pdf/internal/pdfio"
	"pdf/internal/revision"
)

// UnredactFile removes redaction overlays from inputPath and writes outputPath.
// If outputPath is empty, <input>-unredacted.pdf is used.
func UnredactFile(inputPath, outputPath string, opts core.Options) (core.Stats, error) {
	var stats core.Stats
	raw, err := os.ReadFile(inputPath)
	if err != nil {
		return stats, err
	}

	if outputPath == "" {
		outputPath = defaultOutputPath(inputPath)
	}
	if samePath(inputPath, outputPath) {
		return stats, errors.New("output path must not be the input path")
	}
	if err := os.MkdirAll(filepath.Dir(outputPath), 0755); err != nil {
		return stats, err
	}

	stats, err = unredactRawToFile(context.Background(), raw, outputPath, opts)
	if err != nil {
		return stats, err
	}

	if !opts.SkipRevisions {
		revisions, revErr := revision.Extract(raw, inputPath, opts, &stats)
		stats.Revisions = len(revisions)
		if len(revisions) > 0 {
			stats.RevisionDir = filepath.Dir(revisions[0].Path)
		}
		if revErr != nil {
			stats.AddWarning("revision extraction: %v", revErr)
		}
	}

	return stats, nil
}

// Unredact removes redaction overlays from rs and writes the result to w.
// Earlier revisions can only be extracted from UnredactFile, which has a path.
func Unredact(ctx context.Context, rs io.ReadSeeker, w io.Writer, opts core.Options) (core.Stats, error) {
	stats := core.Stats{}
	raw, err := io.ReadAll(rs)
	if err != nil {
		return stats, err
	}
	return unredactRawToWriter(ctx, raw, w, opts)
}

func unredactRawToFile(ctx context.Context, raw []byte, outputPath string, opts core.Options) (core.Stats, error) {
	core.NormalizeOptions(&opts)

	pdfCtx, err := pdfio.Open(ctx, raw, opts)
	if err != nil {
		return core.Stats{}, err
	}

	stats := processContext(ctx, pdfCtx, opts)
	if err := api.WriteContextFile(ctx, pdfCtx, outputPath); err != nil {
		return stats, fmt.Errorf("write PDF: %w", err)
	}
	return stats, nil
}

func unredactRawToWriter(ctx context.Context, raw []byte, w io.Writer, opts core.Options) (core.Stats, error) {
	core.NormalizeOptions(&opts)

	pdfCtx, err := pdfio.Open(ctx, raw, opts)
	if err != nil {
		return core.Stats{}, err
	}

	stats := processContext(ctx, pdfCtx, opts)
	if err := api.WriteContext(ctx, pdfCtx, w); err != nil {
		return stats, fmt.Errorf("write PDF: %w", err)
	}
	return stats, nil
}

func processContext(ctx context.Context, pdfCtx *pdfmodel.Context, opts core.Options) core.Stats {
	stats := core.Stats{
		Pages:   pdfCtx.PageCount,
		PerPage: map[int]int{},
	}
	resolver := newResourceResolver(pdfCtx, ctx, opts, &stats)

	for pageNr := 1; pageNr <= pdfCtx.PageCount; pageNr++ {
		if err := ctx.Err(); err != nil {
			stats.AddWarning("page %d: %v", pageNr, err)
			break
		}

		pageDict, _, inherited, err := pdfCtx.PageDict(ctx, pageNr, false)
		if err != nil {
			stats.AddWarning("page %d: cannot read page dictionary: %v", pageNr, err)
			continue
		}

		var resources types.Dict
		if inherited != nil {
			resources = inherited.Resources
		}

		removed := filterPageContent(ctx, pdfCtx, pageDict, resources, resolver, opts, &stats, pageNr)
		if removed > 0 {
			stats.PerPage[pageNr] += removed
		}

		if !opts.KeepAnnotations {
			removed, err := annotation.Remove(pdfCtx.XRefTable, pageDict, opts)
			if err != nil {
				stats.AddWarning("page %d: cannot remove annotations: %v", pageNr, err)
			} else if removed > 0 {
				stats.Annotations += removed
				stats.PerPage[pageNr] += removed
			}
		}
	}

	return stats
}

func filterPageContent(ctx context.Context, pdfCtx *pdfmodel.Context, pageDict types.Dict, resources types.Dict, resolver *resourceResolver, opts core.Options, stats *core.Stats, pageNr int) int {
	contents, found := pageDict.Find("Contents")
	if !found {
		return 0
	}

	resolved, err := pdfCtx.Dereference(contents)
	if err != nil || resolved == nil {
		if err != nil {
			stats.AddWarning("page %d: cannot resolve content: %v", pageNr, err)
		}
		return 0
	}

	switch v := resolved.(type) {
	case types.StreamDict:
		updated, removed, changed := filterContentStream(ctx, pdfCtx, &v, resources, resolver, opts, stats, pageNr)
		if !changed {
			return 0
		}
		if ir, ok := contents.(types.IndirectRef); ok {
			if entry, found := pdfCtx.Find(ir.ObjectNumber.Value()); found {
				entry.Object = updated
			}
		} else {
			pageDict.Update("Contents", updated)
		}
		return removed

	case types.Array:
		total := 0
		directChanged := false
		for i, item := range v {
			itemResolved, err := pdfCtx.Dereference(item)
			if err != nil || itemResolved == nil {
				continue
			}
			sd, ok := itemResolved.(types.StreamDict)
			if !ok {
				continue
			}
			updated, removed, changed := filterContentStream(ctx, pdfCtx, &sd, resources, resolver, opts, stats, pageNr)
			if !changed {
				continue
			}
			total += removed
			if ir, ok := item.(types.IndirectRef); ok {
				if entry, found := pdfCtx.Find(ir.ObjectNumber.Value()); found {
					entry.Object = updated
				}
			} else {
				v[i] = updated
				directChanged = true
			}
		}
		if directChanged {
			if ir, ok := contents.(types.IndirectRef); ok {
				if entry, found := pdfCtx.Find(ir.ObjectNumber.Value()); found {
					entry.Object = v
				}
			} else {
				pageDict.Update("Contents", v)
			}
		}
		return total
	}

	return 0
}

func filterContentStream(ctx context.Context, pdfCtx *pdfmodel.Context, sd *types.StreamDict, resources types.Dict, resolver *resourceResolver, opts core.Options, stats *core.Stats, pageNr int) (types.StreamDict, int, bool) {
	if err := sd.DecodeWithLimit(pdfCtx.Conf.DecodeLimit()); err != nil {
		stats.AddWarning("page %d: cannot decode content stream: %v", pageNr, err)
		return *sd, 0, false
	}

	child := resolver.forResources(resources)
	out, removed, err := content.Filter(sd.Content, opts, stats, fmt.Sprintf("page %d", pageNr), child)
	if err != nil {
		stats.AddWarning("page %d: cannot filter content stream: %v", pageNr, err)
		return *sd, 0, false
	}
	if removed == 0 {
		return *sd, 0, false
	}

	sd.Content = out
	if err := sd.Encode(); err != nil {
		stats.AddWarning("page %d: cannot encode content stream: %v", pageNr, err)
		return *sd, 0, false
	}
	return *sd, removed, true
}

func defaultOutputPath(inputPath string) string {
	ext := filepath.Ext(inputPath)
	return strings.TrimSuffix(inputPath, ext) + "-unredacted.pdf"
}

func samePath(a, b string) bool {
	absA, errA := filepath.Abs(a)
	absB, errB := filepath.Abs(b)
	if errA != nil || errB != nil {
		return filepath.Clean(a) == filepath.Clean(b)
	}
	return absA == absB
}
