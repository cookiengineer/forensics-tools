package archiver

import "archive/zip"
import "bufio"
import "errors"
import "fmt"
import "io"
import "os"
import "path/filepath"
import "strconv"
import "time"

import "github.com/bodgit/sevenzip"
import "github.com/nwaples/rardecode/v2"

import "archive/arx"
import "archive/compress"
import "archive/crxx"
import "archive/formats"
import "archive/fsx"
import "archive/tarx"
import "archive/zipx"

func readTarHeader(file *os.File, compression formats.Compression) ([]byte, error) {

	_, err := file.Seek(0, io.SeekStart)

	if err != nil {
		return nil, err
	}

	reader, err := compress.NewReader(compression, file)

	if err != nil {
		return nil, err
	}

	defer reader.Close()

	buffered := bufio.NewReaderSize(reader, 1024)
	header := make([]byte, 512)
	n, err := io.ReadFull(buffered, header)

	if err != nil && err != io.EOF && err != io.ErrUnexpectedEOF {
		return nil, err
	}

	return header[0:n], nil

}

func rawDestination(input string, suffix string) string {

	stem := formats.Stem(filepath.Base(input))
	destination := filepath.Join(filepath.Dir(input), stem)

	if filepath.Clean(destination) == filepath.Clean(input) {
		destination = filepath.Join(filepath.Dir(input), filepath.Base(input)+".unpacked")
	}

	return destination

}

func unpackRaw(input string, file *os.File, format formats.Info, options Options) (string, fsx.Stats, error) {

	var stats fsx.Stats

	destination := options.Output

	if destination == "" {
		destination = rawDestination(input, format.Suffix)
	}

	destination_path, err := filepath.Abs(destination)

	if err != nil {
		return "", stats, err
	}

	if filepath.Clean(destination_path) == filepath.Clean(input) {
		return "", stats, errors.New("refusing to overwrite the input file")
	}

	if info, err := os.Stat(destination_path); err == nil {

		if info.IsDir() {
			return "", stats, errors.New("output path is a directory: " + destination_path)
		}

		if !options.Force {
			return "", stats, errors.New("output already exists: " + destination_path)
		}

	} else if !os.IsNotExist(err) {
		return "", stats, err
	}

	err = os.MkdirAll(filepath.Dir(destination_path), 0o755)

	if err != nil {
		return "", stats, err
	}

	temporary, err := os.CreateTemp(filepath.Dir(destination_path), "."+filepath.Base(destination_path)+".tmp-*")

	if err != nil {
		return "", stats, err
	}

	temporary_path := temporary.Name()
	success := false

	defer func() {

		temporary.Close()

		if !success {
			os.Remove(temporary_path)
		}

	}()

	_, err = file.Seek(0, io.SeekStart)

	if err != nil {
		return "", stats, err
	}

	reader, err := compress.NewReader(format.Compression, file)

	if err != nil {
		return "", stats, err
	}

	written, err := io.Copy(temporary, reader)

	close_reader_err := reader.Close()

	if err != nil {
		return "", stats, close_reader_err
	}

	if close_reader_err != nil {
		return "", stats, close_reader_err
	}

	err = temporary.Sync()

	if err != nil {
		return "", stats, err
	}

	err = temporary.Close()

	if err != nil {
		return "", stats, err
	}

	err = os.Chmod(temporary_path, 0o644)

	if err != nil {
		return "", stats, err
	}

	if options.Force {
		os.Remove(destination_path)
	}

	err = os.Rename(temporary_path, destination_path)

	if err != nil {
		return "", stats, err
	}

	success = true
	stats.Files = 1
	stats.Bytes = written

	return destination_path, stats, nil

}

func replaceDestination(source string, destination string, force bool) error {

	_, err := os.Lstat(destination)

	if err == nil {

		if !force {
			return errors.New("output already exists: " + destination)
		}

		backup := destination + ".bak-" + strconv.Itoa(os.Getpid()) + "-" + strconv.FormatInt(time.Now().UnixNano(), 10)

		err = os.Rename(destination, backup)

		if err != nil {
			return err
		}

		err = os.Rename(source, destination)

		if err != nil {
			os.Rename(backup, destination)
			return err
		}

		return os.RemoveAll(backup)

	} else if !os.IsNotExist(err) {
		return err
	}

	return os.Rename(source, destination)

}

func unpackSevenZip(path string, extractor *fsx.Extractor) error {

	reader, err := sevenzip.OpenReader(path)

	if err != nil {
		return err
	}

	defer reader.Close()

	for _, file := range reader.File {

		mode := file.Mode()

		if file.FileInfo().IsDir() {
			err = extractor.AddDir(file.Name, mode, file.Modified)
		} else if mode&os.ModeSymlink != 0 {
			content, open_err := file.Open()
			if open_err != nil {
				return open_err
			}
			target, read_err := io.ReadAll(io.LimitReader(content, 1024*1024))
			content.Close()
			if read_err != nil {
				return read_err
			}
			err = extractor.AddSymlink(file.Name, string(target), file.Modified)
		} else {
			content, open_err := file.Open()
			if open_err != nil {
				return open_err
			}
			err = extractor.AddFile(file.Name, content, mode, file.Modified)
			content.Close()
		}

		if err != nil {
			return fmt.Errorf("cannot extract %q: %w", file.Name, err)
		}

	}

	return nil

}

func unpackRar(path string, extractor *fsx.Extractor) error {

	reader, err := rardecode.OpenReader(path)

	if err != nil {
		return err
	}

	defer reader.Close()

	for {

		header, err := reader.Next()

		if err == io.EOF {
			break
		}

		if err != nil {
			return err
		}

		if header.IsDir {
			err = extractor.AddDir(header.Name, header.Mode(), header.ModificationTime)
		} else if header.LinkTarget != "" {
			err = extractor.AddSymlink(header.Name, header.LinkTarget, header.ModificationTime)
		} else {
			err = extractor.AddFile(header.Name, reader, header.Mode(), header.ModificationTime)
		}

		if err != nil {
			return fmt.Errorf("cannot extract %q: %w", header.Name, err)
		}

	}

	return nil

}

func unpackDeb(file *os.File, size int64, extractor *fsx.Extractor) error {

	reader, err := arx.NewReader(file, size)

	if err != nil {
		return err
	}

	for {

		member, err := reader.Next()

		if err == io.EOF {
			break
		}

		if err != nil {
			return err
		}

		err = extractor.AddFile(member.Name, member.Open(file), member.Mode, member.ModTime)

		if err != nil {
			return fmt.Errorf("cannot extract %q: %w", member.Name, err)
		}

	}

	return nil

}

// Unpack extracts an archive and returns the destination path and statistics.
func Unpack(input string, options Options) (string, fsx.Stats, error) {

	var stats fsx.Stats

	input_path, err := filepath.Abs(input)

	if err != nil {
		return "", stats, err
	}

	info, err := os.Stat(input_path)

	if err != nil {
		return "", stats, err
	}

	if info.IsDir() {
		return "", stats, errors.New("input is a directory")
	}

	format, err := formats.DetectFile(input_path)

	if err != nil {
		return "", stats, err
	}

	file, err := os.Open(input_path)

	if err != nil {
		return "", stats, err
	}

	defer file.Close()

	if format.IsRawCompression() {

		header, err := readTarHeader(file, format.Compression)

		if err != nil {
			return "", stats, err
		}

		if !formats.IsTarPayload(header) {
			return unpackRaw(input_path, file, format, options)
		}

		format.Kind = formats.Tar
		format.Container = true

	}

	if !format.Container {
		return "", stats, errors.New("unsupported archive format")
	}

	stem := formats.Stem(filepath.Base(input_path))

	if stem == "" || stem == "." || stem == string(filepath.Separator) {
		stem = filepath.Base(input_path) + ".unpacked"
	}

	destination := options.Output

	if destination == "" {
		cwd, err := os.Getwd()
		if err != nil {
			return "", stats, err
		}
		destination = filepath.Join(cwd, stem)
	}

	destination_path, err := filepath.Abs(destination)

	if err != nil {
		return "", stats, err
	}

	if filepath.Clean(destination_path) == filepath.Clean(input_path) {
		return "", stats, errors.New("refusing to overwrite the input file")
	}

	if _, err := os.Lstat(destination_path); err == nil && !options.Force {
		return "", stats, errors.New("output already exists: " + destination_path)
	} else if err != nil && !os.IsNotExist(err) {
		return "", stats, err
	}

	err = os.MkdirAll(filepath.Dir(destination_path), 0o755)

	if err != nil {
		return "", stats, err
	}

	staging, err := os.MkdirTemp(filepath.Dir(destination_path), "."+filepath.Base(destination_path)+".tmp-")

	if err != nil {
		return "", stats, err
	}

	defer os.RemoveAll(staging)

	err = os.Chmod(staging, 0o755)

	if err != nil {
		return "", stats, err
	}

	extractor, err := fsx.NewExtractor(staging)

	if err != nil {
		return "", stats, err
	}

	switch format.Kind {
	case formats.Tar:

		_, err = file.Seek(0, io.SeekStart)
		if err != nil {
			return "", stats, err
		}

		reader, err := compress.NewReader(format.Compression, file)
		if err != nil {
			return "", stats, err
		}

		_, err = tarx.Unpack(reader, extractor)
		close_err := reader.Close()

		if err != nil {
			return "", stats, err
		}

		if close_err != nil {
			return "", stats, close_err
		}

	case formats.Zip:

		zip_reader, err := zip.NewReader(file, info.Size())
		if err != nil {
			return "", stats, err
		}

		_, err = zipx.Unpack(zip_reader, extractor)

		if err != nil {
			return "", stats, err
		}

	case formats.Crx:

		zip_reader, _, err := crxx.Open(file, info.Size())
		if err != nil {
			return "", stats, err
		}

		_, err = zipx.Unpack(zip_reader, extractor)

		if err != nil {
			return "", stats, err
		}

	case formats.Deb:

		err = unpackDeb(file, info.Size(), extractor)

		if err != nil {
			return "", stats, err
		}

	case formats.SevenZip:

		err = unpackSevenZip(input_path, extractor)

		if err != nil {
			return "", stats, err
		}

	case formats.Rar:

		err = unpackRar(input_path, extractor)

		if err != nil {
			return "", stats, err
		}

	default:
		return "", stats, fmt.Errorf("unpacking %s archives is not supported", format.Name())
	}

	err = extractor.Finish()

	if err != nil {
		return "", stats, err
	}

	entries, err := os.ReadDir(staging)

	if err != nil {
		return "", stats, err
	}

	source := staging

	if len(entries) == 1 && entries[0].IsDir() {
		source = filepath.Join(staging, entries[0].Name())
	}

	err = replaceDestination(source, destination_path, options.Force)

	if err != nil {
		return "", stats, err
	}

	stats = extractor.Stats

	return destination_path, stats, nil

}
