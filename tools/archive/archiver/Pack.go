package archiver

import "errors"
import "fmt"
import "io"
import "os"
import "path/filepath"
import "strings"

import "archive/compress"
import "archive/formats"
import "archive/fsx"
import "archive/tarx"
import "archive/zipx"

func within(root string, path string) bool {

	relative, err := filepath.Rel(root, path)

	if err != nil {
		return false
	}

	return relative == "." || (relative != ".." && !strings.HasPrefix(relative, ".."+string(filepath.Separator)))

}

// Pack creates an archive from a directory or compresses a single file.
// Directory archives contain a single root folder named after the source
// directory. Single-file compression uses raw codecs such as .Z.
func Pack(input string, options Options) (string, fsx.Stats, error) {

	var stats fsx.Stats

	input_path, err := filepath.Abs(input)

	if err != nil {
		return "", stats, err
	}

	info, err := os.Stat(input_path)

	if err != nil {
		return "", stats, err
	}

	is_directory := info.IsDir()
	is_file := info.Mode().IsRegular()

	if !is_directory && !is_file {
		return "", stats, errors.New("input is not a regular file or directory: " + input)
	}

	root_name := filepath.Base(input_path)

	if is_directory && (input_path == string(filepath.Separator) || root_name == "" || root_name == "." || root_name == string(filepath.Separator)) {
		return "", stats, errors.New("cannot pack a filesystem root directory")
	}

	output := options.Output

	if output == "" {

		if is_directory {
			output = root_name + ".tar.gz"
		} else {
			output = root_name + ".Z"
		}

	}

	output_path, err := filepath.Abs(output)

	if err != nil {
		return "", stats, err
	}

	format, ok := formats.DetectSuffix(filepath.Base(output_path))

	if !ok {
		return "", stats, fmt.Errorf("unsupported output format %q", filepath.Ext(output_path))
	}

	if !format.Writable && !format.External {
		return "", stats, fmt.Errorf("cannot create %s archives", format.Suffix)
	}

	if !format.External {

		if is_directory {

			if format.Kind != formats.Tar && format.Kind != formats.Zip {
				return "", stats, fmt.Errorf("output format %q requires a file input", format.Suffix)
			}

		} else {

			if !format.IsRawCompression() {
				return "", stats, fmt.Errorf("output format %q requires a directory input", format.Suffix)
			}

		}

	}

	if output_path == input_path || (is_directory && within(output_path, input_path)) {
		return "", stats, errors.New("output cannot be the input path or one of its parents")
	}

	if info, err := os.Stat(output_path); err == nil {

		if info.IsDir() {
			return "", stats, errors.New("output path is a directory: " + output_path)
		}

		if !options.Force {
			return "", stats, errors.New("output already exists: " + output_path)
		}

	} else if !os.IsNotExist(err) {
		return "", stats, err
	}

	if format.External {
		return packExternal(input_path, output_path, format, is_directory, options)
	}

	err = os.MkdirAll(filepath.Dir(output_path), 0o755)

	if err != nil {
		return "", stats, err
	}

	temporary, err := os.CreateTemp(filepath.Dir(output_path), "."+filepath.Base(output_path)+".tmp-*")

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

	skip := make(map[string]struct{})

	skip[output_path] = struct{}{}
	skip[temporary_path] = struct{}{}

	var compression_writer io.WriteCloser
	var pack_stats fsx.Stats

	compression_writer, err = compress.NewWriter(format.Compression, temporary)

	if err != nil {
		return "", stats, err
	}

	if is_directory {

		switch format.Kind {
		case formats.Tar:
			pack_stats, err = tarx.Pack(compression_writer, input_path, root_name, skip)
		case formats.Zip:
			pack_stats, err = zipx.Pack(compression_writer, input_path, root_name, skip)
		}

	} else {

		input_file, open_err := os.Open(input_path)

		if open_err != nil {
			compression_writer.Close()
			return "", stats, open_err
		}

		written, copy_err := io.Copy(compression_writer, input_file)
		close_err := input_file.Close()

		if copy_err != nil {
			compression_writer.Close()
			return "", stats, copy_err
		}

		if close_err != nil {
			compression_writer.Close()
			return "", stats, close_err
		}

		pack_stats.Files = 1
		pack_stats.Bytes = written

	}

	if err != nil {
		compression_writer.Close()
		return "", pack_stats, err
	}

	err = compression_writer.Close()

	if err != nil {
		return "", pack_stats, err
	}

	err = temporary.Sync()

	if err != nil {
		return "", pack_stats, err
	}

	err = temporary.Close()

	if err != nil {
		return "", pack_stats, err
	}

	err = os.Chmod(temporary_path, 0o644)

	if err != nil {
		return "", pack_stats, err
	}

	err = replaceDestination(temporary_path, output_path, options.Force)

	if err != nil {
		return "", pack_stats, err
	}

	success = true
	stats = pack_stats

	return output_path, stats, nil

}
