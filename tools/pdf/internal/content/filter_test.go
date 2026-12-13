package content

import (
	"testing"

	"pdf/internal/core"
)

func runContentFilter(t *testing.T, input string) (string, core.Stats) {
	t.Helper()
	stats := &core.Stats{}
	out, _, err := Filter([]byte(input), core.Options{DarkThreshold: 0.2, MinSize: 4}, stats, "test", nil)
	if err != nil {
		t.Fatalf("filter: %v", err)
	}
	return string(out), *stats
}

func countOperator(t *testing.T, content, operator string) int {
	t.Helper()
	tokens, err := lexContent([]byte(content))
	if err != nil {
		t.Fatalf("lex output: %v", err)
	}
	count := 0
	for _, tok := range tokens {
		if !tok.operand && tok.text == operator {
			count++
		}
	}
	return count
}

func TestFilterRemovesDarkRectangle(t *testing.T) {
	input := "q\n0.00392 0 0.00392 rg\n10 10 100 20 re\nb\n" +
		"0 0 1 rg\n200 10 20 20 re\nf\nQ\n"

	out, stats := runContentFilter(t, input)
	if stats.Vectors != 1 {
		t.Fatalf("expected 1 removed vector, got %d", stats.Vectors)
	}
	if got := countOperator(t, out, "re"); got != 1 {
		t.Fatalf("expected 1 remaining rectangle, got %d", got)
	}
	if got := countOperator(t, out, "b"); got != 0 {
		t.Fatalf("expected dark fill operator removed, got %d", got)
	}
	if got := countOperator(t, out, "f"); got != 1 {
		t.Fatalf("expected blue fill kept, got %d", got)
	}
}

func TestFilterKeepsNonDarkRectangle(t *testing.T) {
	input := "0 0 1 rg\n10 10 100 20 re\nf\n"
	out, stats := runContentFilter(t, input)
	if stats.Vectors != 0 {
		t.Fatalf("expected no removed vectors, got %d", stats.Vectors)
	}
	if got := countOperator(t, out, "re"); got != 1 {
		t.Fatalf("expected rectangle kept, got %d", got)
	}
}

func TestFilterKeepsThinDarkRectangle(t *testing.T) {
	input := "0.00392 0 0.00392 rg\n10 10 100 2 re\nf\n"
	out, stats := runContentFilter(t, input)
	if stats.Vectors != 0 {
		t.Fatalf("expected no removed vectors, got %d", stats.Vectors)
	}
	if got := countOperator(t, out, "re"); got != 1 {
		t.Fatalf("expected thin rectangle kept, got %d", got)
	}
}

func TestFilterUsesCurrentTransform(t *testing.T) {
	input := "2 0 0 2 0 0 cm\n0 0 0 rg\n3 3 3 3 re\nf\n"
	_, stats := runContentFilter(t, input)
	if stats.Vectors != 1 {
		t.Fatalf("expected scaled rectangle removed, got %d", stats.Vectors)
	}

	input = "0.5 0 0 0.5 0 0 cm\n0 0 0 rg\n4 4 4 4 re\nf\n"
	_, stats = runContentFilter(t, input)
	if stats.Vectors != 0 {
		t.Fatalf("expected small scaled rectangle kept, got %d", stats.Vectors)
	}
}

func TestFilterDoesNotTouchClippingPaths(t *testing.T) {
	input := "0 0 0 rg\n10 10 100 20 re\nW\nf\n"
	out, stats := runContentFilter(t, input)
	if stats.Vectors != 0 {
		t.Fatalf("expected clipping path kept, got %d removed", stats.Vectors)
	}
	if got := countOperator(t, out, "re"); got != 1 {
		t.Fatalf("expected clipping rectangle kept, got %d", got)
	}
}

func TestFilterRemovesAxisAlignedRectanglePath(t *testing.T) {
	input := "0 0 0 rg\n10 10 m\n110 10 l\n110 30 l\n10 30 l\nh\nf\n"
	_, stats := runContentFilter(t, input)
	if stats.Vectors != 1 {
		t.Fatalf("expected rectangle path removed, got %d", stats.Vectors)
	}
}
