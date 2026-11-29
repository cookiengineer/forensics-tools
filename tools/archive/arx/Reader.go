package arx

import "errors"
import "fmt"
import "io"
import "os"
import "strconv"
import "strings"
import "time"

const headerSize = 60
const globalMagic = "!<arch>\n"

// Member describes one file inside an ar archive.
type Member struct {
	Name    string
	Size    int64
	Mode    os.FileMode
	ModTime time.Time
	Offset  int64
}

// Reader iterates over the members of an ar archive.
type Reader struct {
	reader    io.ReaderAt
	size      int64
	offset    int64
	longNames []byte
}

func NewReader(reader io.ReaderAt, size int64) (*Reader, error) {

	if size < int64(len(globalMagic)) {
		return nil, errors.New("ar archive is too small")
	}

	header := make([]byte, len(globalMagic))
	_, err := reader.ReadAt(header, 0)

	if err != nil {
		return nil, err
	}

	if string(header) != globalMagic {
		return nil, errors.New("invalid ar magic bytes")
	}

	return &Reader{
		reader: reader,
		size:   size,
		offset: int64(len(globalMagic)),
	}, nil

}

func parseDecimal(value string) int64 {

	number, _ := strconv.ParseInt(strings.TrimSpace(value), 10, 64)
	return number

}

func parseOctal(value string) os.FileMode {

	number, _ := strconv.ParseUint(strings.TrimSpace(value), 8, 32)
	return os.FileMode(number)

}

func (reader *Reader) readData(offset int64, size int64) ([]byte, error) {

	buffer := make([]byte, size)
	_, err := reader.reader.ReadAt(buffer, offset)

	return buffer, err

}

func (reader *Reader) Next() (*Member, error) {

	for reader.offset+headerSize <= reader.size {

		header := make([]byte, headerSize)
		_, err := reader.reader.ReadAt(header, reader.offset)

		if err != nil {
			return nil, err
		}

		if string(header[58:60]) != "`\n" {
			return nil, fmt.Errorf("invalid ar member header at offset %d", reader.offset)
		}

		name := strings.TrimSpace(string(header[0:16]))
		mod_time := parseDecimal(string(header[16:28]))
		mode := parseOctal(string(header[40:48]))
		size := parseDecimal(string(header[48:58]))
		data_offset := reader.offset + headerSize
		next_offset := data_offset + size

		if size < 0 || next_offset > reader.size {
			return nil, errors.New("ar member size is outside the file")
		}

		if name == "//" {

			reader.longNames, err = reader.readData(data_offset, size)

			if err != nil {
				return nil, err
			}

			reader.offset = next_offset

			if reader.offset%2 != 0 {
				reader.offset++
			}

			continue

		}

		if name == "/" || name == "/SYM64/" {

			reader.offset = next_offset

			if reader.offset%2 != 0 {
				reader.offset++
			}

			continue

		}

		if strings.HasPrefix(name, "#1/") {

			name_length := parseDecimal(name[3:])

			if name_length < 0 || name_length > size {
				return nil, errors.New("invalid BSD ar member name length")
			}

			name_buffer, err := reader.readData(data_offset, name_length)

			if err != nil {
				return nil, err
			}

			name = string(name_buffer)
			data_offset += name_length
			size -= name_length

		} else if strings.HasPrefix(name, "/") && len(name) > 1 {

			offset := parseDecimal(name[1:])

			if offset < 0 || offset >= int64(len(reader.longNames)) {
				return nil, errors.New("invalid GNU ar long name offset")
			}

			remaining := reader.longNames[offset:]
			end := strings.IndexByte(string(remaining), '\n')

			if end >= 0 {
				remaining = remaining[0:end]
			}

			name = strings.TrimSuffix(string(remaining), "/")

		} else {

			name = strings.TrimSuffix(name, "/")

		}

		reader.offset = next_offset

		if reader.offset%2 != 0 {
			reader.offset++
		}

		return &Member{
			Name:    name,
			Size:    size,
			Mode:    mode,
			ModTime: time.Unix(mod_time, 0),
			Offset:  data_offset,
		}, nil

	}

	return nil, io.EOF

}

// Open returns a reader for the member's data.
func (member *Member) Open(reader io.ReaderAt) io.Reader {

	return io.NewSectionReader(reader, member.Offset, member.Size)

}
