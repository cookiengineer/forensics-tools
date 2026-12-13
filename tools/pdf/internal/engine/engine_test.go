package engine

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/pdfcpu/pdfcpu/pkg/api"

	"pdf/internal/core"
	"pdf/internal/pdfio"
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

func imageOverlayPDF(pixel byte) []byte {
	content := "q\n100 0 0 20 50 50 cm\n/Im0 Do\nQ\n"
	image := fmt.Sprintf("<< /Type /XObject /Subtype /Image /Width 1 /Height 1 /ColorSpace /DeviceGray /BitsPerComponent 8 /Length 1 >>\nstream\n%c\nendstream", pixel)
	return buildPDF([]string{
		"<< /Type /Catalog /Pages 2 0 R >>",
		"<< /Type /Pages /Kids [3 0 R] /Count 1 >>",
		"<< /Type /Page /Parent 2 0 R /MediaBox [0 0 300 200] /Resources << /XObject << /Im0 4 0 R >> >> /Contents 5 0 R >>",
		image,
		streamObject(content),
	})
}

func TestImageOverlayRemoval(t *testing.T) {
	tests := []struct {
		name  string
		pixel byte
		want  int
	}{
		{name: "black", pixel: 0, want: 1},
		{name: "white", pixel: 255, want: 0},
		{name: "gray", pixel: 100, want: 0},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var out bytes.Buffer
			stats, err := Unredact(context.Background(), bytes.NewReader(imageOverlayPDF(tc.pixel)), &out, core.Options{SkipRevisions: true})
			if err != nil {
				t.Fatalf("Unredact: %v", err)
			}
			if stats.Images != tc.want {
				t.Fatalf("expected %d image overlay(s), got %d", tc.want, stats.Images)
			}

			conf := pdfio.NewConfiguration(core.Options{})
			if _, err := api.ReadAndValidate(context.Background(), bytes.NewReader(out.Bytes()), conf); err != nil {
				t.Fatalf("output does not validate: %v", err)
			}
		})
	}
}

func TestFormXObjectVectorRemoval(t *testing.T) {
	formContent := "0 0 0 rg\n10 10 50 20 re\nf\n"
	form := fmt.Sprintf("<< /Type /XObject /Subtype /Form /BBox [0 0 100 100] /Resources << >> /Length %d >>\nstream\n%s\nendstream", len(formContent), formContent)
	pdf := buildPDF([]string{
		"<< /Type /Catalog /Pages 2 0 R >>",
		"<< /Type /Pages /Kids [3 0 R] /Count 1 >>",
		"<< /Type /Page /Parent 2 0 R /MediaBox [0 0 300 200] /Resources << /XObject << /Fm0 4 0 R >> >> /Contents 5 0 R >>",
		form,
		streamObject("q\n/Fm0 Do\nQ\n"),
	})

	var out bytes.Buffer
	stats, err := Unredact(context.Background(), bytes.NewReader(pdf), &out, core.Options{SkipRevisions: true})
	if err != nil {
		t.Fatalf("Unredact: %v", err)
	}
	if stats.Vectors != 1 {
		t.Fatalf("expected 1 form vector removed, got %d", stats.Vectors)
	}
	if stats.Forms != 1 {
		t.Fatalf("expected 1 modified form, got %d", stats.Forms)
	}

	conf := pdfio.NewConfiguration(core.Options{})
	if _, err := api.ReadAndValidate(context.Background(), bytes.NewReader(out.Bytes()), conf); err != nil {
		t.Fatalf("output does not validate: %v", err)
	}
}

func TestAnnotationRemoval(t *testing.T) {
	annots := "<< /Type /Annot /Subtype /Redact /Rect [10 10 100 20] /DA (/Helv 12 Tf 0 g) >>"
	pdf := buildPDF([]string{
		"<< /Type /Catalog /Pages 2 0 R >>",
		"<< /Type /Pages /Kids [3 0 R] /Count 1 >>",
		"<< /Type /Page /Parent 2 0 R /MediaBox [0 0 300 200] /Annots [4 0 R] >>",
		annots,
	})

	var out bytes.Buffer
	stats, err := Unredact(context.Background(), bytes.NewReader(pdf), &out, core.Options{SkipRevisions: true})
	if err != nil {
		t.Fatalf("Unredact: %v", err)
	}
	if stats.Annotations != 1 {
		t.Fatalf("expected 1 annotation removed, got %d", stats.Annotations)
	}

	conf := pdfio.NewConfiguration(core.Options{})
	ctx, err := api.ReadAndValidate(context.Background(), bytes.NewReader(out.Bytes()), conf)
	if err != nil {
		t.Fatalf("output does not validate: %v", err)
	}
	pageDict, _, _, err := ctx.PageDict(context.Background(), 1, false)
	if err != nil {
		t.Fatalf("page dict: %v", err)
	}
	if _, found := pageDict.Find("Annots"); found {
		t.Fatal("expected annotation array to be removed")
	}
}

func TestMalformedRedactFallsBackToPermissiveRead(t *testing.T) {
	annots := "<< /Type /Annot /Subtype /Redact /Rect [10 10 100 20] >>"
	pdf := buildPDF([]string{
		"<< /Type /Catalog /Pages 2 0 R >>",
		"<< /Type /Pages /Kids [3 0 R] /Count 1 >>",
		"<< /Type /Page /Parent 2 0 R /MediaBox [0 0 300 200] /Annots [4 0 R] >>",
		annots,
	})

	var out bytes.Buffer
	stats, err := Unredact(context.Background(), bytes.NewReader(pdf), &out, core.Options{SkipRevisions: true})
	if err != nil {
		t.Fatalf("Unredact: %v", err)
	}
	if stats.Annotations != 1 {
		t.Fatalf("expected malformed redaction annotation removed, got %d", stats.Annotations)
	}
}

func TestUnredactSecretPDF(t *testing.T) {
	input := filepath.Join("..", "..", "..", "references", "secret.pdf")
	if _, err := os.Stat(input); err != nil {
		t.Skipf("test PDF not available: %v", err)
	}

	tmp := t.TempDir()
	first := filepath.Join(tmp, "secret-unredacted.pdf")
	stats, err := UnredactFile(input, first, core.Options{SkipRevisions: true})
	if err != nil {
		t.Fatalf("UnredactFile: %v", err)
	}
	if stats.Pages != 1 {
		t.Fatalf("expected 1 page, got %d", stats.Pages)
	}
	if stats.Vectors != 12 {
		t.Fatalf("expected 12 removed vectors, got %d", stats.Vectors)
	}
	if stats.Images != 0 {
		t.Fatalf("expected no image overlays, got %d", stats.Images)
	}

	conf := pdfio.NewConfiguration(core.Options{})
	if _, err := api.ReadAndValidate(context.Background(), bytes.NewReader(mustReadFile(t, first)), conf); err != nil {
		t.Fatalf("output does not validate: %v", err)
	}

	second := filepath.Join(tmp, "secret-unredacted-2.pdf")
	stats, err = UnredactFile(first, second, core.Options{SkipRevisions: true})
	if err != nil {
		t.Fatalf("second UnredactFile: %v", err)
	}
	if stats.Vectors != 0 || stats.Images != 0 || stats.Annotations != 0 {
		t.Fatalf("expected idempotent output, got vectors=%d images=%d annotations=%d", stats.Vectors, stats.Images, stats.Annotations)
	}
}

func mustReadFile(t *testing.T, path string) []byte {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	return data
}
