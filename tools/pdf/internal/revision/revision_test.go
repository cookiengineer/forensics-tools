package revision

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"pdf/internal/core"
)

func buildPDF(objects []string) []byte {
	var b bytes.Buffer
	b.WriteString("%PDF-1.7\n%\xe2\xe3\xcf\xd3\n")

	offsets := make([]int, len(objects)+1)
	for i, obj := range objects {
		offsets[i+1] = b.Len()
		fmt.Fprintf(&b, "%d 0 obj\n%s\nendobj\n", i+1, obj)
	}

	xrefOffset := b.Len()
	fmt.Fprintf(&b, "xref\n0 %d\n", len(objects)+1)
	b.WriteString("0000000000 65535 f \n")
	for i := 1; i <= len(objects); i++ {
		fmt.Fprintf(&b, "%010d 00000 n \n", offsets[i])
	}
	fmt.Fprintf(&b, "trailer\n<< /Size %d /Root 1 0 R >>\nstartxref\n%d\n%%%%EOF\n", len(objects)+1, xrefOffset)

	return b.Bytes()
}

func streamObject(content string) string {
	return fmt.Sprintf("<< /Length %d >>\nstream\n%s\nendstream", len(content), content)
}

func TestFindEnds(t *testing.T) {
	raw := []byte("%PDF-1.4\n%%EOF\nfirst\n%%EOF\nsecond\n%%EOF\n")
	ends := FindEnds(raw)
	if len(ends) != 2 {
		t.Fatalf("expected 2 earlier revision ends, got %d", len(ends))
	}
	if !bytes.Contains(raw[:ends[1]], []byte("first")) {
		t.Fatal("second revision does not include first update")
	}
	if bytes.Contains(raw[:ends[1]], []byte("second")) {
		t.Fatal("second revision unexpectedly includes second update")
	}
}

func TestFindEndsLinearized(t *testing.T) {
	raw := []byte("%PDF-1.4\n/Linearized 1\n%%EOF\nfirst\n%%EOF\nsecond\n%%EOF\n")
	ends := FindEnds(raw)
	if len(ends) != 1 {
		t.Fatalf("expected 1 earlier revision end, got %d", len(ends))
	}
	if !bytes.Contains(raw[:ends[0]], []byte("first")) {
		t.Fatal("revision does not include first update")
	}
	if bytes.Contains(raw[:ends[0]], []byte("second")) {
		t.Fatal("revision unexpectedly includes second update")
	}
}

func TestFindEndsSingle(t *testing.T) {
	if ends := FindEnds([]byte("%PDF-1.4\n%%EOF\n")); len(ends) != 0 {
		t.Fatalf("expected no revisions, got %d", len(ends))
	}
}

func TestExtract(t *testing.T) {
	base := buildPDF([]string{
		"<< /Type /Catalog /Pages 2 0 R >>",
		"<< /Type /Pages /Kids [3 0 R] /Count 1 >>",
		"<< /Type /Page /Parent 2 0 R /MediaBox [0 0 100 100] /Contents 4 0 R >>",
		streamObject("q\nQ\n"),
	})
	raw := append(append([]byte{}, base...), []byte("\n%%EOF\n")...)

	tmp := t.TempDir()
	dir := filepath.Join(tmp, "revisions")
	stats := &core.Stats{}
	revisions, err := Extract(raw, filepath.Join(tmp, "sample.pdf"), core.Options{RevisionsDir: dir}, stats)
	if err != nil {
		t.Fatalf("Extract: %v", err)
	}
	if len(revisions) != 1 {
		t.Fatalf("expected 1 revision, got %d", len(revisions))
	}
	if !revisions[0].Valid {
		t.Fatalf("expected revision to validate, warnings: %v", stats.Warnings)
	}
	if revisions[0].Pages != 1 {
		t.Fatalf("expected 1 page, got %d", revisions[0].Pages)
	}
	if _, err := os.Stat(revisions[0].Path); err != nil {
		t.Fatalf("revision file: %v", err)
	}
}
