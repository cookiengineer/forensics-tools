package compress

import "bufio"
import "errors"
import "fmt"
import "io"

const (
	compressMagic0 = 0x1f
	compressMagic1 = 0x9d
	compressClear  = 256
	compressFirst  = 257
)

type bitReader struct {
	reader io.Reader
	buffer byte
	bits   uint8
}

func (reader *bitReader) ReadBits(count int) (int, error) {

	value := 0

	for bit := 0; bit < count; bit++ {

		if reader.bits == 0 {

			buffer := make([]byte, 1)
			_, err := io.ReadFull(reader.reader, buffer)

			if err != nil {
				return 0, err
			}

			reader.buffer = buffer[0]
			reader.bits = 8

		}

		value |= int(reader.buffer&1) << bit
		reader.buffer >>= 1
		reader.bits--

	}

	return value, nil

}

type compressReader struct {
	reader    *bitReader
	maxBits   int
	blockMode bool
	first     int
	width     int
	next      int
	table     [][]byte
	output    []byte
	previous  []byte
	err       error
}

// NewCompressReader decodes the classic Unix compress (.Z) format.
func NewCompressReader(r io.Reader) (io.ReadCloser, error) {

	header := make([]byte, 3)
	_, err := io.ReadFull(r, header)

	if err != nil {
		return nil, err
	}

	if header[0] != compressMagic0 || header[1] != compressMagic1 {
		return nil, errors.New("invalid compress (.Z) magic bytes")
	}

	flags := header[2]
	max_bits := int(flags & 0x1f)
	block_mode := flags&0x80 != 0

	if max_bits < 9 || max_bits > 16 {
		return nil, fmt.Errorf("invalid compress (.Z) maximum code width %d", max_bits)
	}

	decoder := &compressReader{
		reader:    &bitReader{reader: r},
		maxBits:   max_bits,
		blockMode: block_mode,
		first:     compressFirst,
	}

	if !block_mode {
		decoder.first = 256
	}

	decoder.Reset()

	return decoder, nil

}

func (reader *compressReader) Reset() {

	reader.width = 9
	reader.next = reader.first
	reader.table = make([][]byte, 1<<reader.maxBits)
	reader.output = reader.output[:0]
	reader.previous = reader.previous[:0]

	for index := 0; index < 256; index++ {
		reader.table[index] = []byte{byte(index)}
	}

}

func (reader *compressReader) Read(buffer []byte) (int, error) {

	if len(buffer) == 0 {
		return 0, nil
	}

	if reader.err != nil {
		return 0, reader.err
	}

	written := 0

	for written < len(buffer) {

		if len(reader.output) > 0 {

			count := copy(buffer[written:], reader.output)
			reader.output = reader.output[count:]
			written += count

			continue

		}

		code, err := reader.reader.ReadBits(reader.width)

		if err != nil {
			reader.err = err

			if written > 0 {
				return written, nil
			}

			return 0, err
		}

		if reader.blockMode && code == compressClear {
			reader.Reset()
			continue
		}

		var entry []byte

		if len(reader.previous) == 0 {

			if code < 0 || code > 255 {
				reader.err = errors.New("invalid first compress code")
				return written, reader.err
			}

			entry = []byte{byte(code)}

		} else if code < reader.next && code < len(reader.table) && reader.table[code] != nil {

			entry = reader.table[code]

		} else if code == reader.next && reader.next < len(reader.table) {

			entry = make([]byte, len(reader.previous)+1)
			copy(entry, reader.previous)
			entry[len(reader.previous)] = reader.previous[0]

		} else {

			reader.err = errors.New("invalid compress code")
			return written, reader.err

		}

		reader.output = append(reader.output, entry...)

		if len(reader.previous) > 0 && reader.next < len(reader.table) {

			new_entry := make([]byte, len(reader.previous)+1)
			copy(new_entry, reader.previous)
			new_entry[len(reader.previous)] = entry[0]

			reader.table[reader.next] = new_entry
			reader.next++

			if reader.next == (1<<reader.width) && reader.width < reader.maxBits {
				reader.width++
			}

		}

		reader.previous = append(reader.previous[:0], entry...)

	}

	return written, nil

}

func (reader *compressReader) Close() error {

	return nil

}

type bitWriter struct {
	writer *bufio.Writer
	buffer byte
	bits   uint8
}

func (writer *bitWriter) WriteBits(code int, count int) error {

	for bit := 0; bit < count; bit++ {

		if code&(1<<bit) != 0 {
			writer.buffer |= 1 << writer.bits
		}

		writer.bits++

		if writer.bits == 8 {

			err := writer.writer.WriteByte(writer.buffer)

			if err != nil {
				return err
			}

			writer.buffer = 0
			writer.bits = 0

		}

	}

	return nil

}

func (writer *bitWriter) Flush() error {

	if writer.bits > 0 {

		err := writer.writer.WriteByte(writer.buffer)

		if err != nil {
			return err
		}

		writer.buffer = 0
		writer.bits = 0

	}

	return nil

}

type compressWriter struct {
	writer  *bufio.Writer
	bits    bitWriter
	dict    map[string]int
	literal [256]string
	width   int
	next    int
	maxBits int
	pending string
	closed  bool
}

// NewCompressWriter encodes the classic Unix compress (.Z) format.
func NewCompressWriter(w io.Writer) (io.WriteCloser, error) {

	writer := &compressWriter{
		writer:  bufio.NewWriter(w),
		maxBits: 16,
		width:   9,
		next:    compressFirst,
		dict:    make(map[string]int),
	}

	for index := 0; index < 256; index++ {

		literal := string([]byte{byte(index)})
		writer.literal[index] = literal
		writer.dict[literal] = index

	}

	header := []byte{compressMagic0, compressMagic1, byte(writer.maxBits) | 0x80}
	_, err := writer.writer.Write(header)

	if err != nil {
		return nil, err
	}

	writer.bits.writer = writer.writer

	return writer, nil

}

func (writer *compressWriter) WriteCodes(code int) error {

	return writer.bits.WriteBits(code, writer.width)

}

func (writer *compressWriter) Write(buffer []byte) (int, error) {

	if writer.closed {
		return 0, errors.New("compress writer is closed")
	}

	for index, value := range buffer {

		literal := writer.literal[value]

		if writer.pending == "" {
			writer.pending = literal
			continue
		}

		combined := writer.pending + literal

		if _, ok := writer.dict[combined]; ok {
			writer.pending = combined
			continue
		}

		err := writer.WriteCodes(writer.dict[writer.pending])

		if err != nil {
			return index, err
		}

		if writer.next == (1<<writer.width) && writer.width < writer.maxBits {
			writer.width++
		}

		if writer.next < (1 << writer.maxBits) {

			writer.dict[combined] = writer.next
			writer.next++

		}

		writer.pending = literal

	}

	return len(buffer), nil

}

func (writer *compressWriter) Close() error {

	if writer.closed {
		return nil
	}

	writer.closed = true

	if writer.pending != "" {

		err := writer.WriteCodes(writer.dict[writer.pending])

		if err != nil {
			return err
		}

	}

	err := writer.bits.Flush()

	if err != nil {
		return err
	}

	return writer.writer.Flush()

}
