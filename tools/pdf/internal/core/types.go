package core

import (
	"fmt"
	"math"
)

// Options controls PDF unredaction.
type Options struct {
	// DarkThreshold is the maximum RGB component value still considered dark.
	// The zero value selects 0.2, matching unredact.tools.
	DarkThreshold float64

	// MinSize is the minimum width/height of a redaction box in points.
	// The zero value selects 4.
	MinSize float64

	// Password is used to open encrypted PDFs.
	Password string

	// KeepAnnotations disables removal of redaction annotations.
	KeepAnnotations bool

	// SkipImageOverlays disables removal of dark image overlays.
	SkipImageOverlays bool

	// SkipRevisions disables extraction of earlier incremental revisions.
	SkipRevisions bool

	// RevisionsDir overrides the directory used for extracted revisions.
	RevisionsDir string
}

// Stats summarises what was found and removed.
type Stats struct {
	Pages       int
	Vectors     int
	Images      int
	Annotations int
	Forms       int
	Revisions   int
	RevisionDir string
	PerPage     map[int]int
	Warnings    []string

	warningSet map[string]bool
}

// AddWarning records a de-duplicated warning.
func (s *Stats) AddWarning(format string, args ...interface{}) {
	msg := fmt.Sprintf(format, args...)
	if s.warningSet == nil {
		s.warningSet = map[string]bool{}
	}
	if s.warningSet[msg] {
		return
	}
	s.warningSet[msg] = true
	s.Warnings = append(s.Warnings, msg)
}

// NormalizeOptions fills in default values.
func NormalizeOptions(opts *Options) {
	if opts.DarkThreshold <= 0 || opts.DarkThreshold > 1 {
		opts.DarkThreshold = 0.2
	}
	if opts.MinSize <= 0 {
		opts.MinSize = 4
	}
}

// Matrix is a PDF transformation matrix in the form [a b c d e f].
type Matrix struct {
	A, B, C, D, E, F float64
}

// IdentityMatrix returns the identity transformation matrix.
func IdentityMatrix() Matrix {
	return Matrix{A: 1, D: 1}
}

// ConcatMatrix concatenates m with ctm, matching the PDF cm operator.
func ConcatMatrix(m, ctm Matrix) Matrix {
	return Matrix{
		A: m.A*ctm.A + m.B*ctm.C,
		B: m.A*ctm.B + m.B*ctm.D,
		C: m.C*ctm.A + m.D*ctm.C,
		D: m.C*ctm.B + m.D*ctm.D,
		E: m.E*ctm.A + m.F*ctm.C + ctm.E,
		F: m.E*ctm.B + m.F*ctm.D + ctm.F,
	}
}

// Apply transforms a point with m.
func (m Matrix) Apply(x, y float64) (float64, float64) {
	return m.A*x + m.C*y + m.E, m.B*x + m.D*y + m.F
}

// Point is a point in PDF user space.
type Point struct {
	X, Y float64
}

// BoundingBox is an axis-aligned bounding box.
type BoundingBox struct {
	minX, minY float64
	maxX, maxY float64
	valid      bool
}

// Add expands the bounding box to include p.
func (b *BoundingBox) Add(p Point) {
	if !b.valid {
		b.minX, b.maxX = p.X, p.X
		b.minY, b.maxY = p.Y, p.Y
		b.valid = true
		return
	}
	if p.X < b.minX {
		b.minX = p.X
	}
	if p.X > b.maxX {
		b.maxX = p.X
	}
	if p.Y < b.minY {
		b.minY = p.Y
	}
	if p.Y > b.maxY {
		b.maxY = p.Y
	}
}

// Valid reports whether the bounding box contains at least one point.
func (b BoundingBox) Valid() bool {
	return b.valid
}

// MinX returns the minimum x coordinate.
func (b BoundingBox) MinX() float64 {
	return b.minX
}

// MaxX returns the maximum x coordinate.
func (b BoundingBox) MaxX() float64 {
	return b.maxX
}

// MinY returns the minimum y coordinate.
func (b BoundingBox) MinY() float64 {
	return b.minY
}

// MaxY returns the maximum y coordinate.
func (b BoundingBox) MaxY() float64 {
	return b.maxY
}

// Width returns the absolute bounding box width.
func (b BoundingBox) Width() float64 {
	if !b.valid {
		return 0
	}
	return math.Abs(b.maxX - b.minX)
}

// Height returns the absolute bounding box height.
func (b BoundingBox) Height() float64 {
	if !b.valid {
		return 0
	}
	return math.Abs(b.maxY - b.minY)
}

// RGBColor is a fill or stroke colour.
type RGBColor struct {
	R, G, B float64
	Known   bool
}

// CMYKToRGB converts CMYK components to RGB.
func CMYKToRGB(c, m, y, k float64) (float64, float64, float64) {
	return (1 - c) * (1 - k), (1 - m) * (1 - k), (1 - y) * (1 - k)
}

// ColorSpaceComponents returns the number of components for a known colour space.
func ColorSpaceComponents(name string) int {
	switch name {
	case "DeviceGray", "G", "CalGray":
		return 1
	case "DeviceRGB", "RGB", "CalRGB":
		return 3
	case "DeviceCMYK", "CMYK":
		return 4
	default:
		return 0
	}
}

// MaxFloat returns the largest value.
func MaxFloat(values ...float64) float64 {
	m := values[0]
	for _, v := range values[1:] {
		if v > m {
			m = v
		}
	}
	return m
}
