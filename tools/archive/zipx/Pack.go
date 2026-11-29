package zipx

import "archive/zip"
import "fmt"
import "io"
import "os"
import "path"
import "strings"

import "archive/fsx"

func archiveName(root_name string, entry fsx.Entry) string {

	if entry.Name == "" {
		return root_name + "/"
	}

	return path.Join(root_name, entry.Name)

}

// Pack writes a directory tree to a zip stream. The archive always starts with
// a root directory named root_name.
func Pack(writer io.Writer, root string, root_name string, skip map[string]struct{}) (fsx.Stats, error) {

	var stats fsx.Stats

	zip_writer := zip.NewWriter(writer)

	err := fsx.Walk(root, skip, func(entry fsx.Entry) error {

		name := archiveName(root_name, entry)

		switch entry.Kind {
		case fsx.Directory:

			if !strings.HasSuffix(name, "/") {
				name += "/"
			}

			header, err := zip.FileInfoHeader(entry.Info)

			if err != nil {
				return err
			}

			header.Name = name
			header.Method = zip.Store

			_, err = zip_writer.CreateHeader(header)

			if err != nil {
				return err
			}

			stats.Dirs++

		case fsx.Regular:

			header, err := zip.FileInfoHeader(entry.Info)

			if err != nil {
				return err
			}

			header.Name = name
			header.Method = zip.Deflate

			file_writer, err := zip_writer.CreateHeader(header)

			if err != nil {
				return err
			}

			file, err := os.Open(entry.Path)

			if err != nil {
				return err
			}

			written, err := io.Copy(file_writer, file)

			close_err := file.Close()

			if err != nil {
				return err
			}

			if close_err != nil {
				return close_err
			}

			if written != entry.Size {
				return fmt.Errorf("short read while packing %q", entry.Path)
			}

			stats.Files++
			stats.Bytes += written

		case fsx.Symlink:

			header, err := zip.FileInfoHeader(entry.Info)

			if err != nil {
				return err
			}

			header.Name = name
			header.Method = zip.Store
			header.SetMode(entry.Mode | os.ModeSymlink)

			file_writer, err := zip_writer.CreateHeader(header)

			if err != nil {
				return err
			}

			_, err = io.WriteString(file_writer, entry.Link)

			if err != nil {
				return err
			}

			stats.Symlinks++

		default:

			stats.Skipped++

		}

		return nil

	})

	if err != nil {
		zip_writer.Close()
		return stats, err
	}

	err = zip_writer.Close()

	return stats, err

}
