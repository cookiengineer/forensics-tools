package progress

import "fmt"
import "io"
import "os"
import "strings"
import "sync"
import "time"

type Bar struct {
	Label     string
	Total     int64
	Current   int64
	Unit      string
	UnitBytes int64
	Out       io.Writer
	TTY       bool

	mutex       sync.Mutex
	start       time.Time
	lastRender  time.Time
	lastCurrent int64
	lastTime    time.Time
	finished    bool
}

func New(label string, total int64, unit string, unitBytes int64) *Bar {

	output := io.Writer(os.Stderr)
	tty := false

	if stat, err := os.Stderr.Stat(); err == nil {
		tty = stat.Mode()&os.ModeCharDevice != 0
	}

	now := time.Now()

	return &Bar{
		Label:     label,
		Total:     total,
		Unit:      unit,
		UnitBytes: unitBytes,
		Out:       output,
		TTY:       tty,
		start:     now,
		lastTime:  now,
	}

}

func (bar *Bar) SetTotal(total int64) {

	bar.mutex.Lock()
	defer bar.mutex.Unlock()

	bar.Total = total

}

func (bar *Bar) Add(value int64) {

	bar.mutex.Lock()
	defer bar.mutex.Unlock()

	bar.Current += value
	bar.renderLocked(false)

}

func (bar *Bar) Set(value int64) {

	bar.mutex.Lock()
	defer bar.mutex.Unlock()

	bar.Current = value
	bar.renderLocked(false)

}

func (bar *Bar) Finish() {

	bar.mutex.Lock()
	defer bar.mutex.Unlock()

	if bar.finished {
		return
	}

	if bar.Total > 0 {
		bar.Current = bar.Total
	}

	bar.finished = true

	if !bar.TTY && bar.Total > 0 && bar.lastCurrent == bar.Current {
		return
	}

	bar.renderLocked(true)

	if bar.TTY {
		fmt.Fprintln(bar.Out)
	}

}

func (bar *Bar) Fail() {

	bar.mutex.Lock()
	defer bar.mutex.Unlock()

	if bar.finished {
		return
	}

	bar.finished = true

	if !bar.TTY && bar.Total > 0 && bar.lastCurrent == bar.Current {
		return
	}

	bar.renderLocked(true)

	if bar.TTY {
		fmt.Fprintln(bar.Out)
	}

}

func (bar *Bar) renderLocked(force bool) {

	if bar.Out == nil || bar.finished == false && bar.Total == 0 && bar.Current == 0 {
		return
	}

	now := time.Now()

	if !force {

		minInterval := 100 * time.Millisecond

		if !bar.TTY {
			minInterval = 2 * time.Second
		}

		if now.Sub(bar.lastRender) < minInterval {
			return
		}

	}

	line := bar.formatLocked(now)

	if bar.TTY {
		fmt.Fprintf(bar.Out, "\r%s\x1b[K", line)
	} else {
		fmt.Fprintln(bar.Out, line)
	}

	bar.lastRender = now
	bar.lastCurrent = bar.Current
	bar.lastTime = now

}

func (bar *Bar) formatLocked(now time.Time) string {

	total := bar.Total
	current := bar.Current

	if total > 0 && current > total {
		current = total
	}

	if total <= 0 {

		line := fmt.Sprintf("%s %d %s", bar.Label, current, bar.Unit)
		elapsed := now.Sub(bar.start).Seconds()

		if elapsed > 0 && bar.UnitBytes > 0 {

			rate := float64(current*bar.UnitBytes) / elapsed
			line += " " + formatRate(rate)

		}

		return line

	}

	percent := float64(current) / float64(total) * 100.0

	width := 20
	filled := 0

	if total > 0 {
		filled = int(float64(current) / float64(total) * float64(width))
	}

	if filled < 0 {
		filled = 0
	}

	if filled > width {
		filled = width
	}

	barText := strings.Repeat("=", filled)

	if filled < width {
		barText += ">"
		barText += strings.Repeat(" ", width-filled-1)
	}

	line := fmt.Sprintf(
		"%s [%s] %d/%d %s %.1f%%",
		bar.Label,
		barText,
		current,
		total,
		bar.Unit,
		percent,
	)

	elapsed := now.Sub(bar.start).Seconds()

	if elapsed > 0 {

		if bar.UnitBytes > 0 {

			bytes := float64(current * bar.UnitBytes)
			rate := bytes / elapsed

			line += " " + formatRate(rate)

			if rate > 0 && total > 0 && current < total {
				remaining := float64((total - current) * bar.UnitBytes)
				line += " ETA " + formatDuration(time.Duration(remaining/rate*float64(time.Second)))
			}

		} else {

			rate := float64(current) / elapsed

			if rate > 0 {
				line += fmt.Sprintf(" %.1f %s/s", rate, bar.Unit)
			}

		}

	}

	return line

}

func formatRate(bytesPerSecond float64) string {

	const (
		kib = 1024.0
		mib = 1024.0 * 1024.0
		gib = 1024.0 * 1024.0 * 1024.0
	)

	switch {

	case bytesPerSecond >= gib:
		return fmt.Sprintf("%.1f GiB/s", bytesPerSecond/gib)
	case bytesPerSecond >= mib:
		return fmt.Sprintf("%.1f MiB/s", bytesPerSecond/mib)
	case bytesPerSecond >= kib:
		return fmt.Sprintf("%.1f KiB/s", bytesPerSecond/kib)
	default:
		return fmt.Sprintf("%.1f B/s", bytesPerSecond)

	}

}

func formatDuration(duration time.Duration) string {

	if duration < 0 || duration > 100*time.Hour {
		return "--:--"
	}

	hours := int(duration.Hours())
	minutes := int(duration.Minutes()) % 60
	seconds := int(duration.Seconds()) % 60

	if hours > 0 {
		return fmt.Sprintf("%02d:%02d:%02d", hours, minutes, seconds)
	}

	return fmt.Sprintf("%02d:%02d", minutes, seconds)

}
