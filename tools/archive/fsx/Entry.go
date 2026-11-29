package fsx

import "io/fs"
import "os"
import "time"

type Kind int

const (
	Directory Kind = iota
	Regular
	Symlink
	Other
)

// Entry is a normalized filesystem entry used by the packers.
type Entry struct {
	Name    string
	Path    string
	Kind    Kind
	Mode    os.FileMode
	ModTime time.Time
	Size    int64
	Link    string
	Info    fs.FileInfo
}

// Stats summarizes an archive operation.
type Stats struct {
	Files    int
	Dirs     int
	Symlinks int
	Skipped  int
	Bytes    int64
}

func (stats *Stats) Add(other Stats) {

	stats.Files += other.Files
	stats.Dirs += other.Dirs
	stats.Symlinks += other.Symlinks
	stats.Skipped += other.Skipped
	stats.Bytes += other.Bytes

}
