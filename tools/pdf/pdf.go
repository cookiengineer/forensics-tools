// Package pdf removes incomplete redactions from PDF files.
package pdf

import (
	"context"
	"io"

	"pdf/internal/core"
	"pdf/internal/engine"
	"pdf/internal/revision"
)

// Options controls PDF unredaction.
type Options = core.Options

// Stats summarises what was found and removed.
type Stats = core.Stats

// RevisionInfo describes an earlier revision carved out of a PDF file.
type RevisionInfo = revision.Info

// UnredactFile removes redaction overlays from inputPath and writes outputPath.
// If outputPath is empty, <input>-unredacted.pdf is used.
func UnredactFile(inputPath, outputPath string, opts Options) (Stats, error) {
	return engine.UnredactFile(inputPath, outputPath, opts)
}

// Unredact removes redaction overlays from rs and writes the result to w.
// Earlier revisions can only be extracted from UnredactFile, which has a path.
func Unredact(ctx context.Context, rs io.ReadSeeker, w io.Writer, opts Options) (Stats, error) {
	return engine.Unredact(ctx, rs, w, opts)
}
