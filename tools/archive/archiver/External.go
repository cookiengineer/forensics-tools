package archiver

import "bytes"
import "errors"
import "fmt"
import "os"
import "os/exec"
import "path/filepath"
import "strconv"
import "strings"
import "time"

import "archive/formats"
import "archive/fsx"

func measure(input string, is_directory bool) fsx.Stats {

	var stats fsx.Stats

	if !is_directory {

		info, err := os.Stat(input)

		if err == nil {
			stats.Files = 1
			stats.Bytes = info.Size()
		}

		return stats

	}

	fsx.Walk(input, nil, func(entry fsx.Entry) error {

		switch entry.Kind {
		case fsx.Directory:
			stats.Dirs++
		case fsx.Regular:
			stats.Files++
			stats.Bytes += entry.Size
		case fsx.Symlink:
			stats.Symlinks++
		default:
			stats.Skipped++
		}

		return nil

	})

	return stats

}

func findProgram(names ...string) (string, error) {

	for _, name := range names {

		path, err := exec.LookPath(name)

		if err == nil {
			return path, nil
		}

	}

	return "", fmt.Errorf("none of the external programs %s were found", strings.Join(names, ", "))

}

func externalCommand(format formats.Info) ([]string, error) {

	switch format.Kind {
	case formats.SevenZip:
		return []string{"7z", "7zz"}, nil
	case formats.Rar:
		return []string{"rar", "rar5"}, nil
	default:
		return nil, fmt.Errorf("no external writer is available for %s", format.Name())
	}

}

func packExternal(input_path string, output_path string, format formats.Info, is_directory bool, options Options) (string, fsx.Stats, error) {

	var stats fsx.Stats

	if options.NoExternal {
		return "", stats, fmt.Errorf("%s write support requires an external tool, but external fallback is disabled", format.Name())
	}

	if is_directory && within(input_path, output_path) {
		return "", stats, errors.New("output cannot be inside the input directory when using an external writer")
	}

	program_names, err := externalCommand(format)

	if err != nil {
		return "", stats, err
	}

	program, err := findProgram(program_names...)

	if err != nil {
		return "", stats, err
	}

	err = os.MkdirAll(filepath.Dir(output_path), 0o755)

	if err != nil {
		return "", stats, err
	}

	extension := filepath.Ext(output_path)
	temporary_path := strings.TrimSuffix(output_path, extension) + ".tmp-" + strconv.Itoa(os.Getpid()) + "-" + strconv.FormatInt(time.Now().UnixNano(), 10) + extension

	err = os.Remove(temporary_path)

	if err != nil && !os.IsNotExist(err) {
		return "", stats, err
	}

	argument := filepath.Base(input_path)

	if strings.HasPrefix(argument, "-") {
		argument = "." + string(filepath.Separator) + argument
	}

	var arguments []string

	switch format.Kind {
	case formats.SevenZip:
		arguments = []string{"a", "-t7z", "-snl", "-y", temporary_path, argument}
	case formats.Rar:
		arguments = []string{"a", "-r", "-ol", "-y", temporary_path, argument}
	}

	command := exec.Command(program, arguments...)
	command.Dir = filepath.Dir(input_path)

	var stdout bytes.Buffer
	var stderr bytes.Buffer

	command.Stdout = &stdout
	command.Stderr = &stderr

	stats = measure(input_path, is_directory)

	err = command.Run()

	if err != nil {

		os.Remove(temporary_path)

		message := strings.TrimSpace(stderr.String())

		if message == "" {
			message = strings.TrimSpace(stdout.String())
		}

		if message != "" {
			return "", stats, fmt.Errorf("external %s writer failed: %w: %s", format.Name(), err, message)
		}

		return "", stats, fmt.Errorf("external %s writer failed: %w", format.Name(), err)

	}

	info, err := os.Stat(temporary_path)

	if err != nil {
		return "", stats, fmt.Errorf("external %s writer did not create an archive: %w", format.Name(), err)
	}

	if info.IsDir() {
		os.RemoveAll(temporary_path)
		return "", stats, fmt.Errorf("external %s writer created a directory instead of a file", format.Name())
	}

	err = replaceDestination(temporary_path, output_path, options.Force)

	if err != nil {
		return "", stats, err
	}

	return output_path, stats, nil

}
