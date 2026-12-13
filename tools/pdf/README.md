# PDF Tools

The PDF tools help recover content that is hidden by incomplete redactions.

Many PDF editors draw redaction boxes as black vector shapes or image overlays
without removing the text or image underneath. Others leave unapplied
`/Redact` annotations in the file, and incremental saves can keep older versions
of the document inside the current file.

`pdf-unredact` finds these overlays, removes them, and writes a new PDF. Earlier
incremental revisions can be extracted at the same time.

## Dependencies

- [pdfcpu](https://github.com/pdfcpu/pdfcpu) (Apache-2.0, pure Go, no CGO)

The binary is built with `CGO_ENABLED=0` and is portable across operating
systems and architectures.

## Layout

- `pdf.go` — public `pdf` package and API
- `internal/content` — PDF content-stream lexer and redaction-box filter
- `internal/image` — dark image XObject detection
- `internal/annotation` — redaction annotation removal
- `internal/revision` — earlier-revision extraction
- `internal/pdfio` — pdfcpu configuration and permissive PDF opening
- `internal/engine` — page orchestration and resource resolution
- `internal/core` — shared options, stats and geometry types

## Usage

```bash
# Write secret-unredacted.pdf next to secret.pdf
pdf-unredact secret.pdf

# Choose the output path
pdf-unredact -o visible.pdf secret.pdf

# Also works on the CTF sample in this repository
pdf-unredact ../../references/secret.pdf
```

Options:

```text
-o <file>           output PDF (default <input>-unredacted.pdf)
-password <pw>      password for encrypted PDFs
-threshold <float>  dark fill threshold (default 0.2)
-min-size <float>   minimum box width/height in points (default 4)
-keep-annotations   keep redaction annotations
-no-images          do not remove dark image overlays
-no-revisions       do not extract earlier incremental revisions
-revisions-dir <d>  directory for extracted revisions
```

## What it detects

- dark filled vector rectangles drawn over page content
- dark image XObjects drawn over page content
- unapplied `/Redact` annotations
- dark `/Square`, `/Highlight`, and `/Ink` annotations
- earlier `%%EOF` revisions inside the file

Vector and annotation detection follows the heuristics used by
[unredact.tools](https://github.com/legitbizXYZ/unredact.tools): dark fill
(`max(R,G,B) < 0.2`), a minimum box size of 4 points, and black annotation
colours.

Earlier revisions are written to `<input>-revisions/revision_1.pdf`,
`revision_2.pdf`, and so on.

## Limitations

- Redactions burned into raster pixels cannot be recovered.
- Soft-masked or transparent image overlays are skipped conservatively.
- Dark images drawn outside a `q`/`Q` block are left in place with a warning,
  because removing them could shift subsequent content.
- Extracted revisions are written as raw PDFs and are not automatically
  unredacted. Run `pdf-unredact` on each revision if needed.

## Testing

```bash
cd tools/pdf
go test ./...
```

The integration test uses `references/secret.pdf` when it is available.
