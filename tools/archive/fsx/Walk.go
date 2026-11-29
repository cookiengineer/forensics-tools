package fsx

import "io/fs"
import "os"
import "path/filepath"

// Walk visits root and all entries below it without following symbolic links.
func Walk(root string, skip map[string]struct{}, fn func(Entry) error) error {

	absolute, err := filepath.Abs(root)

	if err != nil {
		return err
	}

	return filepath.WalkDir(absolute, func(path string, dir fs.DirEntry, err error) error {

		if err != nil {
			return err
		}

		if skip != nil {

			if _, ok := skip[path]; ok {
				return nil
			}

		}

		info, err := os.Lstat(path)

		if err != nil {
			return err
		}

		name := ""

		if path != absolute {

			relative, err := filepath.Rel(absolute, path)

			if err != nil {
				return err
			}

			name = filepath.ToSlash(relative)

		}

		entry := Entry{
			Name:    name,
			Path:    path,
			Mode:    info.Mode(),
			ModTime: info.ModTime(),
			Size:    info.Size(),
			Info:    info,
		}

		if info.Mode()&os.ModeSymlink != 0 {

			target, err := os.Readlink(path)

			if err != nil {
				return err
			}

			entry.Kind = Symlink
			entry.Link = target

		} else if info.IsDir() {

			entry.Kind = Directory

		} else if info.Mode().IsRegular() {

			entry.Kind = Regular

		} else {

			entry.Kind = Other

		}

		return fn(entry)

	})

}
