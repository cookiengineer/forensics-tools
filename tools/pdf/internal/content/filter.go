package content

import (
	"math"
	"strconv"
	"strings"

	"pdf/internal/core"
)

// XObjectResolver handles Do operators.
type XObjectResolver interface {
	// HandleDo returns true when the Do operator should be removed.
	HandleDo(name string, ctm core.Matrix, qDepth, cmCount int) bool
}

// Filter removes dark vector redaction boxes and image overlays from a content stream.
// It returns the filtered stream and the number of removed overlays.
func Filter(data []byte, opts core.Options, stats *core.Stats, label string, resolver XObjectResolver) ([]byte, int, error) {
	core.NormalizeOptions(&opts)

	tokens, err := lexContent(data)
	if err != nil {
		return nil, 0, err
	}
	if len(tokens) == 0 {
		return data, 0, nil
	}

	f := &contentFilter{
		opts:     opts,
		stats:    stats,
		label:    label,
		resolver: resolver,
	}
	return f.filter(data, tokens)
}

type contentFilter struct {
	opts     core.Options
	resolver XObjectResolver
	stats    *core.Stats
	label    string
}

type subpath struct {
	start    int
	end      int
	rect     bool
	hasCurve bool
	points   []core.Point
	bbox     core.BoundingBox
}

type gstate struct {
	ctm     core.Matrix
	fill    core.RGBColor
	fillCS  int
	cmCount int
}

func (f *contentFilter) warning(format string, args ...interface{}) {
	if f.stats == nil {
		return
	}
	prefix := f.label
	if prefix == "" {
		prefix = "content"
	}
	f.stats.AddWarning(prefix+": "+format, args...)
}

func (f *contentFilter) filter(data []byte, tokens []contentToken) ([]byte, int, error) {
	drop := make([]bool, len(tokens))
	state := gstate{
		ctm:    core.IdentityMatrix(),
		fill:   core.RGBColor{Known: true},
		fillCS: 1,
	}
	stack := make([]gstate, 0, 8)
	operands := make([]int, 0, 8)
	path := make([]*subpath, 0, 4)
	var current *subpath
	clipPending := false
	vectors := 0
	images := 0

	for i, tok := range tokens {
		if tok.operand {
			operands = append(operands, i)
			continue
		}

		switch tok.text {
		case "q":
			stack = append(stack, state)
			state.cmCount = 0
		case "Q":
			if len(stack) > 0 {
				state = stack[len(stack)-1]
				stack = stack[:len(stack)-1]
			}
		case "cm":
			if vals, ok := operandNumbers(tokens, operands, 6); ok {
				state.ctm = core.ConcatMatrix(core.Matrix{
					A: vals[0], B: vals[1], C: vals[2],
					D: vals[3], E: vals[4], F: vals[5],
				}, state.ctm)
				state.cmCount++
			}
		case "cs":
			if name, ok := lastOperandName(tokens, operands); ok {
				state.fillCS = core.ColorSpaceComponents(name)
			}
		case "g":
			if v, ok := lastOperandNumber(tokens, operands); ok {
				state.fill = core.RGBColor{R: v, G: v, B: v, Known: true}
				state.fillCS = 1
			}
		case "rg":
			if vals, ok := operandNumbers(tokens, operands, 3); ok {
				state.fill = core.RGBColor{R: vals[0], G: vals[1], B: vals[2], Known: true}
				state.fillCS = 3
			}
		case "k":
			if vals, ok := operandNumbers(tokens, operands, 4); ok {
				r, g, b := core.CMYKToRGB(vals[0], vals[1], vals[2], vals[3])
				state.fill = core.RGBColor{R: r, G: g, B: b, Known: true}
				state.fillCS = 4
			}
		case "sc", "scn":
			setColorFromOperands(&state, tokens, operands)
		case "m":
			if vals, ok := operandNumbers(tokens, operands, 2); ok {
				p := transformPoint(state.ctm, vals[0], vals[1])
				current = &subpath{
					start:  operandStart(operands, 2),
					end:    i,
					points: []core.Point{p},
				}
				current.bbox.Add(p)
				path = append(path, current)
			}
		case "l":
			if current != nil {
				if vals, ok := operandNumbers(tokens, operands, 2); ok {
					p := transformPoint(state.ctm, vals[0], vals[1])
					current.points = append(current.points, p)
					current.bbox.Add(p)
					current.end = i
					if current.rect {
						current.rect = false
						current.hasCurve = true
					}
				}
			}
		case "c":
			if current != nil {
				if vals, ok := operandNumbers(tokens, operands, 6); ok {
					for j := 0; j < 6; j += 2 {
						current.bbox.Add(transformPoint(state.ctm, vals[j], vals[j+1]))
					}
					current.end = i
					current.hasCurve = true
				}
			}
		case "v", "y":
			if current != nil {
				if vals, ok := operandNumbers(tokens, operands, 4); ok {
					for j := 0; j < 4; j += 2 {
						current.bbox.Add(transformPoint(state.ctm, vals[j], vals[j+1]))
					}
					current.end = i
					current.hasCurve = true
				}
			}
		case "re":
			if vals, ok := operandNumbers(tokens, operands, 4); ok {
				x, y, w, h := vals[0], vals[1], vals[2], vals[3]
				sp := &subpath{start: operandStart(operands, 4), end: i, rect: true}
				for _, p := range []core.Point{
					{X: x, Y: y},
					{X: x + w, Y: y},
					{X: x, Y: y + h},
					{X: x + w, Y: y + h},
				} {
					sp.bbox.Add(transformPoint(state.ctm, p.X, p.Y))
				}
				path = append(path, sp)
				current = sp
			}
		case "h":
			if current != nil {
				current.end = i
			}
		case "W", "W*":
			clipPending = true
		case "f", "F", "f*", "b", "B", "b*", "B*":
			// Fill operators paint the current path. If the path is also used
			// as a clipping path we leave it alone, because removing subpaths
			// would change the clip region.
			if !clipPending {
				allRemoved := true
				any := false
				for _, sp := range path {
					any = true
					if f.isRedactionSubpath(sp, state.fill) {
						for j := sp.start; j <= sp.end; j++ {
							drop[j] = true
						}
						vectors++
					} else {
						allRemoved = false
					}
				}
				if any && allRemoved {
					drop[i] = true
				}
			}
			path = path[:0]
			current = nil
			clipPending = false
		case "n", "S", "s":
			path = path[:0]
			current = nil
			clipPending = false
		case "Do":
			if f.resolver != nil {
				if name, ok := lastOperandName(tokens, operands); ok {
					if f.resolver.HandleDo(name, state.ctm, len(stack), state.cmCount) {
						drop[i] = true
						images++
					}
				}
			}
		}

		operands = operands[:0]
	}

	if vectors == 0 && images == 0 {
		return data, 0, nil
	}

	if f.stats != nil {
		f.stats.Vectors += vectors
		f.stats.Images += images
	}

	return joinTokens(tokens, drop), vectors + images, nil
}

func (f *contentFilter) isRedactionSubpath(sp *subpath, fill core.RGBColor) bool {
	if sp == nil || !sp.bbox.Valid() || !fill.Known {
		return false
	}
	if core.MaxFloat(fill.R, fill.G, fill.B) >= f.opts.DarkThreshold {
		return false
	}
	if !sp.rect {
		if sp.hasCurve || !isAxisAlignedRectangle(sp.points) {
			return false
		}
	}
	return sp.bbox.Width() > f.opts.MinSize && sp.bbox.Height() > f.opts.MinSize
}

func isAxisAlignedRectangle(points []core.Point) bool {
	if len(points) < 4 {
		return false
	}
	if len(points) > 4 {
		// Drop a repeated closing point.
		if samePoint(points[0], points[len(points)-1]) {
			points = points[:len(points)-1]
		}
	}
	if len(points) != 4 {
		return false
	}

	var b core.BoundingBox
	for _, p := range points {
		b.Add(p)
	}
	if b.Width() == 0 || b.Height() == 0 {
		return false
	}

	const epsilon = 0.01
	for _, p := range points {
		onX := math.Abs(p.X-b.MinX()) <= epsilon || math.Abs(p.X-b.MaxX()) <= epsilon
		onY := math.Abs(p.Y-b.MinY()) <= epsilon || math.Abs(p.Y-b.MaxY()) <= epsilon
		if !onX || !onY {
			return false
		}
	}
	return true
}

func samePoint(a, b core.Point) bool {
	const epsilon = 0.001
	return math.Abs(a.X-b.X) <= epsilon && math.Abs(a.Y-b.Y) <= epsilon
}

func transformPoint(ctm core.Matrix, x, y float64) core.Point {
	tx, ty := ctm.Apply(x, y)
	return core.Point{X: tx, Y: ty}
}

func setColorFromOperands(state *gstate, tokens []contentToken, operands []int) {
	if len(operands) == 0 {
		return
	}
	if strings.HasPrefix(tokens[operands[len(operands)-1]].text, "/") {
		// Pattern colour space.
		state.fill = core.RGBColor{}
		return
	}

	count := 0
	for start := len(operands); start > 0 && count < 4; start-- {
		if _, err := strconv.ParseFloat(tokens[operands[start-1]].text, 64); err != nil {
			break
		}
		count++
	}
	if count == 0 {
		state.fill = core.RGBColor{}
		return
	}

	if state.fillCS == 0 {
		switch count {
		case 1, 3, 4:
			state.fillCS = count
		default:
			state.fill = core.RGBColor{}
			return
		}
	}
	if count < state.fillCS {
		state.fill = core.RGBColor{}
		return
	}

	vals, ok := operandNumbers(tokens, operands, state.fillCS)
	if !ok {
		state.fill = core.RGBColor{}
		return
	}

	switch state.fillCS {
	case 1:
		state.fill = core.RGBColor{R: vals[0], G: vals[0], B: vals[0], Known: true}
	case 3:
		state.fill = core.RGBColor{R: vals[0], G: vals[1], B: vals[2], Known: true}
	case 4:
		r, g, b := core.CMYKToRGB(vals[0], vals[1], vals[2], vals[3])
		state.fill = core.RGBColor{R: r, G: g, B: b, Known: true}
	default:
		state.fill = core.RGBColor{}
	}
}

func operandNumbers(tokens []contentToken, operands []int, n int) ([]float64, bool) {
	if len(operands) < n {
		return nil, false
	}
	start := len(operands) - n
	vals := make([]float64, n)
	for i := 0; i < n; i++ {
		v, err := strconv.ParseFloat(tokens[operands[start+i]].text, 64)
		if err != nil {
			return nil, false
		}
		vals[i] = v
	}
	return vals, true
}

func operandStart(operands []int, n int) int {
	if len(operands) < n {
		return 0
	}
	return operands[len(operands)-n]
}

func lastOperandNumber(tokens []contentToken, operands []int) (float64, bool) {
	if len(operands) == 0 {
		return 0, false
	}
	v, err := strconv.ParseFloat(tokens[operands[len(operands)-1]].text, 64)
	if err != nil {
		return 0, false
	}
	return v, true
}
