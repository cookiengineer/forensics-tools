package zipx

import "archive/zip"
import "fmt"
import "io"
import "os"
import "strings"

import "archive/fsx"

// Unpack extracts a zip archive into an existing extractor.
func Unpack(reader *zip.Reader, extractor *fsx.Extractor) (fsx.Stats, error) {

	for _, file := range reader.File {

		info := file.FileInfo()
		mode := info.Mode()

		if info.IsDir() || strings.HasSuffix(file.Name, "/") {

			err := extractor.AddDir(file.Name, mode, file.Modified)

			if err != nil {
				return extractor.Stats, fmt.Errorf("cannot extract %q: %w", file.Name, err)
			}

			continue

		}

		if mode&os.ModeSymlink != 0 {

			file_reader, err := file.Open()

			if err != nil {
				return extractor.Stats, fmt.Errorf("cannot open %q: %w", file.Name, err)
			}

			target, err := io.ReadAll(io.LimitReader(file_reader, 1024*1024))
			close_err := file_reader.Close()

			if err != nil {
				return extractor.Stats, fmt.Errorf("cannot read symbolic link %q: %w", file.Name, err)
			}

			if close_err != nil {
				return extractor.Stats, close_err
			}

			err = extractor.AddSymlink(file.Name, string(target), file.Modified)

			if err != nil {
				return extractor.Stats, fmt.Errorf("cannot extract %q: %w", file.Name, err)
			}

			continue

		}

		file_reader, err := file.Open()

		if err != nil {
			return extractor.Stats, fmt.Errorf("cannot open %q: %w", file.Name, err)
		}

		err = extractor.AddFile(file.Name, file_reader, mode, file.Modified)

		close_err := file_reader.Close()

		if err != nil {
			return extractor.Stats, fmt.Errorf("cannot extract %q: %w", file.Name, err)
		}

		if close_err != nil {
			return extractor.Stats, close_err
		}

	}

	return extractor.Stats, nil

}
