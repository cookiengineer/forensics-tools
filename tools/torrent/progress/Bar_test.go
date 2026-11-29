package progress

import "bytes"
import "strings"
import "testing"
import "time"

func TestBarProgressAndFinish(t *testing.T) {

	var output bytes.Buffer

	bar := New("pieces", 10, "chunks", 0)
	bar.Out = &output
	bar.TTY = false

	bar.Set(3)

	text := output.String()

	if !strings.Contains(text, "pieces") {
		t.Fatalf("missing label: %q", text)
	}

	if !strings.Contains(text, "3/10 chunks") {
		t.Fatalf("missing counts: %q", text)
	}

	if !strings.Contains(text, "30.0%") {
		t.Fatalf("missing percentage: %q", text)
	}

	bar.Finish()

	text = output.String()

	if !strings.Contains(text, "10/10 chunks") {
		t.Fatalf("finish did not complete the bar: %q", text)
	}

}

func TestBarSetTotal(t *testing.T) {

	var output bytes.Buffer

	bar := New("metadata", 0, "chunks", 16*1024)
	bar.Out = &output
	bar.TTY = false

	bar.SetTotal(12)
	bar.Set(6)

	text := output.String()

	if !strings.Contains(text, "6/12 chunks") {
		t.Fatalf("missing updated counts: %q", text)
	}

}

func TestBarFailKeepsProgress(t *testing.T) {

	var output bytes.Buffer

	bar := New("verify", 10, "chunks", 0)
	bar.Out = &output
	bar.TTY = false

	bar.Set(4)
	bar.Fail()

	text := output.String()

	if !strings.Contains(text, "4/10 chunks") {
		t.Fatalf("failure changed progress: %q", text)
	}

}

func TestBarUnknownTotal(t *testing.T) {

	var output bytes.Buffer

	bar := New("torrent", 0, "bytes", 1)
	bar.Out = &output
	bar.TTY = false

	bar.Add(1024)
	bar.Finish()

	text := output.String()

	if !strings.Contains(text, "torrent 1024 bytes") {
		t.Fatalf("missing byte count: %q", text)
	}

	if strings.Contains(text, "NaN") || strings.Contains(text, "0.0%") {
		t.Fatalf("unexpected percentage formatting for unknown total: %q", text)
	}

}

func TestFormatDuration(t *testing.T) {

	if formatDuration(65*time.Second) != "01:05" {
		t.Fatalf("unexpected short duration: %q", formatDuration(65*time.Second))
	}

	if formatDuration(3661*time.Second) != "01:01:01" {
		t.Fatalf("unexpected long duration: %q", formatDuration(3661*time.Second))
	}

	if formatDuration(-1*time.Second) != "--:--" {
		t.Fatalf("unexpected negative duration: %q", formatDuration(-1*time.Second))
	}

}
