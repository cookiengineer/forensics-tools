package revision

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/pdfcpu/pdfcpu/pkg/api"

	"pdf/internal/core"
	"pdf/internal/pdfio"
)

// Info describes an earlier revision carved out of a PDF file.
type Info struct {
	Index int
	Path  string
	Size  int
	Valid bool
	Pages int
}

// FindEnds returns the byte offsets where earlier incremental revisions end.
func FindEnds(raw []byte) []int {
	ends := make([]int, 0, 4)
	for i := 0; i < len(raw); {
		j := bytes.Index(raw[i:], []byte("%%EOF"))
		if j < 0 {
			break
		}
		end := i + j + len("%%EOF")
		for end < len(raw) && (raw[end] == '\r' || raw[end] == '\n') {
			end++
		}
		ends = append(ends, end)
		i = end
	}

	if len(ends) < 2 {
		return nil
	}

	prefix := raw
	if len(prefix) > 2048 {
		prefix = prefix[:2048]
	}
	if bytes.Contains(prefix, []byte("/Linearized")) {
		ends = ends[1:]
	}

	if len(ends) < 2 {
		return nil
	}
	return ends[:len(ends)-1]
}

// Extract writes all earlier revisions still present in raw to disk.
func Extract(raw []byte, inputPath string, opts core.Options, stats *core.Stats) ([]Info, error) {
	ends := FindEnds(raw)
	if len(ends) == 0 {
		return nil, nil
	}

	dir := opts.RevisionsDir
	if dir == "" {
		base := strings.TrimSuffix(filepath.Base(inputPath), filepath.Ext(inputPath))
		dir = filepath.Join(filepath.Dir(inputPath), base+"-revisions")
	}
	if err := os.MkdirAll(dir, 0755); err != nil {
		return nil, err
	}

	revisions := make([]Info, 0, len(ends))
	for i, end := range ends {
		data := raw[:end]
		path := filepath.Join(dir, fmt.Sprintf("revision_%d.pdf", i+1))
		if err := os.WriteFile(path, data, 0644); err != nil {
			return revisions, err
		}

		info := Info{
			Index: i + 1,
			Path:  path,
			Size:  len(data),
		}

		conf := pdfio.NewConfiguration(opts)
		ctx, err := api.ReadAndValidate(context.Background(), bytes.NewReader(data), conf)
		if err != nil {
			info.Valid = false
			if stats != nil {
				stats.AddWarning("revision %d: cannot parse extracted revision: %v", i+1, err)
			}
		} else {
			info.Valid = true
			info.Pages = ctx.PageCount
		}

		revisions = append(revisions, info)
	}

	return revisions, nil
}
