package tarx

import "archive/tar"
import "fmt"
import "io"

import "archive/fsx"

// Unpack extracts a tar stream into an existing extractor.
func Unpack(reader io.Reader, extractor *fsx.Extractor) (fsx.Stats, error) {

	tar_reader := tar.NewReader(reader)

	for {

		header, err := tar_reader.Next()

		if err == io.EOF {
			break
		}

		if err != nil {
			return extractor.Stats, err
		}

		mode := header.FileInfo().Mode()

		switch header.Typeflag {
		case tar.TypeDir:

			err = extractor.AddDir(header.Name, mode, header.ModTime)

		case tar.TypeReg, tar.TypeRegA:

			err = extractor.AddFile(header.Name, tar_reader, mode, header.ModTime)

		case tar.TypeSymlink:

			err = extractor.AddSymlink(header.Name, header.Linkname, header.ModTime)

		case tar.TypeLink:

			err = extractor.AddHardlink(header.Name, header.Linkname, header.ModTime)

		case tar.TypeXHeader, tar.TypeXGlobalHeader, tar.TypeGNULongName, tar.TypeGNULongLink:

			continue

		default:

			extractor.Stats.Skipped++
			continue

		}

		if err != nil {
			return extractor.Stats, fmt.Errorf("cannot extract %q: %w", header.Name, err)
		}

	}

	return extractor.Stats, nil

}
