package downloader

import "crypto/sha1"
import "errors"
import "fmt"
import "io"
import "os"
import "path/filepath"
import "sort"
import "strings"
import "sync"
import "torrent/progress"
import "torrent/structs"

type OutputFile struct {
	File    *os.File
	Path    string
	RelPath []string
	Offset  int64
	Length  int64
	Padding bool
	Size    int64
}

type Output struct {
	Dir     string
	Torrent *structs.Torrent
	Files   []*OutputFile
	total   int64
	mutex   sync.Mutex
}

func OpenOutput(torrent *structs.Torrent, directory string, force bool) (*Output, error) {

	if torrent == nil {
		return nil, errors.New("downloader: nil torrent")
	}

	if directory == "" {
		directory = "."
	}

	absoluteDirectory, err := filepath.Abs(directory)

	if err != nil {
		return nil, fmt.Errorf("downloader: cannot resolve output directory: %w", err)
	}

	if err := os.MkdirAll(absoluteDirectory, 0755); err != nil {
		return nil, fmt.Errorf("downloader: cannot create output directory: %w", err)
	}

	output := &Output{
		Dir:     absoluteDirectory,
		Torrent: torrent,
		Files:   make([]*OutputFile, 0, len(torrent.Info.Files)),
		total:   torrent.TotalLength(),
	}

	for _, torrentFile := range torrent.Info.Files {

		if torrentFile.Padding {
			output.Files = append(output.Files, &OutputFile{
				Offset:  torrentFile.Offset,
				Length:  torrentFile.Length,
				Padding: true,
			})
			continue
		}

		relativeParts := torrent.RelativePath(torrentFile)

		for _, part := range relativeParts {
			if err := structs.ValidatePathComponent(part); err != nil {
				output.Close(false)
				return nil, fmt.Errorf("downloader: invalid output path: %w", err)
			}
		}

		relativePath := filepath.Join(relativeParts...)
		fullPath := filepath.Join(absoluteDirectory, relativePath)

		checkedPath, err := filepath.Rel(absoluteDirectory, fullPath)

		if err != nil {
			output.Close(false)
			return nil, fmt.Errorf("downloader: cannot validate output path: %w", err)
		}

		if checkedPath == ".." || strings.HasPrefix(checkedPath, ".."+string(filepath.Separator)) || filepath.IsAbs(checkedPath) {
			output.Close(false)
			return nil, fmt.Errorf("downloader: output path escapes directory: %s", relativePath)
		}

		if err := os.MkdirAll(filepath.Dir(fullPath), 0755); err != nil {
			output.Close(false)
			return nil, fmt.Errorf("downloader: cannot create directory for %s: %w", relativePath, err)
		}

		size := int64(0)

		if stat, err := os.Lstat(fullPath); err == nil {

			if stat.Mode()&os.ModeSymlink != 0 {
				output.Close(false)
				return nil, fmt.Errorf("downloader: refusing to use symlink %s", relativePath)
			}

			if stat.IsDir() {
				output.Close(false)
				return nil, fmt.Errorf("downloader: output path is a directory: %s", relativePath)
			}

			size = stat.Size()

			if size > torrentFile.Length {

				if !force {
					output.Close(false)
					return nil, fmt.Errorf("downloader: existing file is larger than expected: %s", relativePath)
				}

				if err := os.Truncate(fullPath, torrentFile.Length); err != nil {
					output.Close(false)
					return nil, fmt.Errorf("downloader: cannot truncate %s: %w", relativePath, err)
				}

				size = torrentFile.Length

			}

		} else if !os.IsNotExist(err) {
			output.Close(false)
			return nil, fmt.Errorf("downloader: cannot inspect %s: %w", relativePath, err)
		}

		file, err := os.OpenFile(fullPath, os.O_CREATE|os.O_RDWR, 0644)

		if err != nil {
			output.Close(false)
			return nil, fmt.Errorf("downloader: cannot open %s: %w", relativePath, err)
		}

		output.Files = append(output.Files, &OutputFile{
			File:    file,
			Path:    fullPath,
			RelPath: relativeParts,
			Offset:  torrentFile.Offset,
			Length:  torrentFile.Length,
			Size:    size,
		})

	}

	return output, nil

}

func (output *Output) HasData() bool {

	output.mutex.Lock()
	defer output.mutex.Unlock()

	for _, file := range output.Files {

		if file.Padding || file.File == nil {
			continue
		}

		if file.Size > 0 {
			return true
		}

	}

	return false

}

func (output *Output) Verify(manager *PieceManager, bar *progress.Bar) error {

	output.mutex.Lock()
	defer output.mutex.Unlock()

	for index := 0; index < manager.Total(); index++ {

		complete, err := output.verifyPiece(manager, index)

		if err != nil {
			return err
		}

		if complete {
			if err := manager.MarkVerified(index); err != nil {
				return err
			}
		}

		if bar != nil {
			bar.Set(int64(index + 1))
		}

	}

	return nil

}

func (output *Output) verifyPiece(manager *PieceManager, index int) (bool, error) {

	length := int(output.Torrent.PieceSize(index))

	if length <= 0 {
		return true, nil
	}

	hash, err := output.Torrent.PieceHash(index)

	if err != nil {
		return false, err
	}

	buffer := make([]byte, length)
	globalOffset := int64(index) * output.Torrent.Info.PieceLength
	globalEnd := globalOffset + int64(length)

	for fileIndex := output.fileIndexAt(globalOffset); fileIndex < len(output.Files); fileIndex++ {

		file := output.Files[fileIndex]

		if file.Offset >= globalEnd {
			break
		}

		if file.Offset+file.Length <= globalOffset {
			continue
		}

		segmentStart := globalOffset

		if file.Offset > segmentStart {
			segmentStart = file.Offset
		}

		segmentEnd := globalEnd

		if file.Offset+file.Length < segmentEnd {
			segmentEnd = file.Offset + file.Length
		}

		if segmentEnd <= segmentStart {
			continue
		}

		if file.Padding {
			continue
		}

		if file.File == nil {
			return false, fmt.Errorf("downloader: missing file handle for %s", file.Path)
		}

		bufferOffset := int(segmentStart - globalOffset)
		fileOffset := segmentStart - file.Offset
		segmentLength := segmentEnd - segmentStart

		if file.Size < fileOffset+segmentLength {
			return false, nil
		}

		read, err := file.File.ReadAt(buffer[bufferOffset:bufferOffset+int(segmentLength)], fileOffset)

		if err != nil && err != io.EOF {
			return false, fmt.Errorf("downloader: cannot read %s: %w", file.Path, err)
		}

		if int64(read) != segmentLength {
			return false, nil
		}

	}

	return sha1.Sum(buffer) == hash, nil

}

func (output *Output) WritePiece(index int, data []byte) error {

	output.mutex.Lock()
	defer output.mutex.Unlock()

	length := int(output.Torrent.PieceSize(index))

	if len(data) != length {
		return fmt.Errorf("downloader: piece %d has length %d, expected %d", index, len(data), length)
	}

	if length <= 0 {
		return nil
	}

	globalOffset := int64(index) * output.Torrent.Info.PieceLength
	globalEnd := globalOffset + int64(length)

	for fileIndex := output.fileIndexAt(globalOffset); fileIndex < len(output.Files); fileIndex++ {

		file := output.Files[fileIndex]

		if file.Offset >= globalEnd {
			break
		}

		if file.Offset+file.Length <= globalOffset {
			continue
		}

		segmentStart := globalOffset

		if file.Offset > segmentStart {
			segmentStart = file.Offset
		}

		segmentEnd := globalEnd

		if file.Offset+file.Length < segmentEnd {
			segmentEnd = file.Offset + file.Length
		}

		if segmentEnd <= segmentStart {
			continue
		}

		if file.Padding {
			continue
		}

		if file.File == nil {
			return fmt.Errorf("downloader: missing file handle for %s", file.Path)
		}

		bufferOffset := int(segmentStart - globalOffset)
		fileOffset := segmentStart - file.Offset
		segmentLength := segmentEnd - segmentStart

		if _, err := file.File.WriteAt(data[bufferOffset:bufferOffset+int(segmentLength)], fileOffset); err != nil {
			return fmt.Errorf("downloader: cannot write %s: %w", file.Path, err)
		}

		if file.Size < fileOffset+segmentLength {
			file.Size = fileOffset + segmentLength
		}

	}

	return nil

}

func (output *Output) Close(success bool) error {

	output.mutex.Lock()
	defer output.mutex.Unlock()

	var firstError error

	for _, file := range output.Files {

		if file.Padding || file.File == nil {
			continue
		}

		if success {

			if err := file.File.Truncate(file.Length); err != nil && firstError == nil {
				firstError = fmt.Errorf("downloader: cannot truncate %s: %w", file.Path, err)
			}

		}

		if err := file.File.Close(); err != nil && firstError == nil {
			firstError = fmt.Errorf("downloader: cannot close %s: %w", file.Path, err)
		}

		file.File = nil

	}

	return firstError

}

func (output *Output) RelativePaths() []string {

	output.mutex.Lock()
	defer output.mutex.Unlock()

	result := make([]string, 0)

	for _, file := range output.Files {

		if file.Padding {
			continue
		}

		result = append(result, filepath.Join(file.RelPath...))

	}

	return result

}

func (output *Output) fileIndexAt(offset int64) int {

	return sort.Search(len(output.Files), func(index int) bool {
		return output.Files[index].Offset+output.Files[index].Length > offset
	})

}
