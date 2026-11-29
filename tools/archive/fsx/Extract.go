package fsx

import "fmt"
import "io"
import "os"
import "path/filepath"
import "time"

type dirMetadata struct {
	Path    string
	Mode    os.FileMode
	ModTime time.Time
}

func fileMode(mode os.FileMode) os.FileMode {

	permission := mode.Perm()

	if permission == 0 {
		return 0o644
	}

	return permission

}

func directoryMode(mode os.FileMode) os.FileMode {

	permission := mode.Perm()

	if permission == 0 {
		return 0o755
	}

	return permission

}

// Extractor writes archive entries beneath a staging root.
type Extractor struct {
	Root  string
	Stats Stats
	Dirs  []dirMetadata
}

func NewExtractor(root string) (*Extractor, error) {

	absolute, err := filepath.Abs(root)

	if err != nil {
		return nil, err
	}

	err = os.MkdirAll(absolute, 0o755)

	if err != nil {
		return nil, err
	}

	return &Extractor{Root: absolute}, nil

}

func removeExisting(path string) error {

	info, err := os.Lstat(path)

	if err != nil {

		if os.IsNotExist(err) {
			return nil
		}

		return err

	}

	if info.IsDir() {
		return os.RemoveAll(path)
	}

	return os.Remove(path)

}

func (extractor *Extractor) AddDir(name string, mode os.FileMode, mod_time time.Time) error {

	target, err := SafeJoin(extractor.Root, name)

	if err != nil {
		return err
	}

	err = EnsureNoSymlinkParents(extractor.Root, target)

	if err != nil {
		return err
	}

	info, err := os.Lstat(target)

	if err == nil && info.Mode()&os.ModeSymlink != 0 {
		err = os.Remove(target)
		if err != nil {
			return err
		}
	} else if err == nil && !info.IsDir() {
		err = removeExisting(target)
		if err != nil {
			return err
		}
	}

	err = os.MkdirAll(target, 0o755)

	if err != nil {
		return err
	}

	extractor.Dirs = append(extractor.Dirs, dirMetadata{
		Path:    target,
		Mode:    mode,
		ModTime: mod_time,
	})

	extractor.Stats.Dirs++

	return nil

}

func (extractor *Extractor) AddFile(name string, reader io.Reader, mode os.FileMode, mod_time time.Time) error {

	target, err := SafeJoin(extractor.Root, name)

	if err != nil {
		return err
	}

	err = EnsureNoSymlinkParents(extractor.Root, target)

	if err != nil {
		return err
	}

	err = os.MkdirAll(filepath.Dir(target), 0o755)

	if err != nil {
		return err
	}

	err = removeExisting(target)

	if err != nil {
		return err
	}

	file, err := os.OpenFile(target, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)

	if err != nil {
		return err
	}

	written, err := io.Copy(file, reader)

	close_err := file.Close()

	if err != nil {
		return err
	}

	if close_err != nil {
		return close_err
	}

	err = os.Chmod(target, fileMode(mode))

	if err != nil {
		return err
	}

	if !mod_time.IsZero() {
		err = os.Chtimes(target, mod_time, mod_time)
		if err != nil {
			return err
		}
	}

	extractor.Stats.Files++
	extractor.Stats.Bytes += written

	return nil

}

func (extractor *Extractor) AddSymlink(name string, link string, mod_time time.Time) error {

	target, err := SafeJoin(extractor.Root, name)

	if err != nil {
		return err
	}

	err = EnsureNoSymlinkParents(extractor.Root, target)

	if err != nil {
		return err
	}

	err = os.MkdirAll(filepath.Dir(target), 0o755)

	if err != nil {
		return err
	}

	err = removeExisting(target)

	if err != nil {
		return err
	}

	err = os.Symlink(link, target)

	if err != nil {
		return fmt.Errorf("cannot create symbolic link %q: %w", name, err)
	}

	extractor.Stats.Symlinks++

	return nil

}

func (extractor *Extractor) AddHardlink(name string, link string, mod_time time.Time) error {

	target, err := SafeJoin(extractor.Root, name)

	if err != nil {
		return err
	}

	link_target, err := SafeJoin(extractor.Root, link)

	if err != nil {
		return err
	}

	err = EnsureNoSymlinkParents(extractor.Root, target)

	if err != nil {
		return err
	}

	err = os.MkdirAll(filepath.Dir(target), 0o755)

	if err != nil {
		return err
	}

	err = removeExisting(target)

	if err != nil {
		return err
	}

	err = os.Link(link_target, target)

	if err != nil {
		return fmt.Errorf("cannot create hard link %q: %w", name, err)
	}

	extractor.Stats.Files++

	return nil

}

// Finish applies directory permissions and timestamps in reverse order.
func (extractor *Extractor) Finish() error {

	for index := len(extractor.Dirs) - 1; index >= 0; index-- {

		entry := extractor.Dirs[index]

		err := os.Chmod(entry.Path, directoryMode(entry.Mode))

		if err != nil {
			return err
		}

		if !entry.ModTime.IsZero() {
			err = os.Chtimes(entry.Path, entry.ModTime, entry.ModTime)
			if err != nil {
				return err
			}
		}

	}

	return nil

}
