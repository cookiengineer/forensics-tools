package compress

import "archive/tar"
import "compress/bzip2"
import "compress/gzip"
import "fmt"
import "io"

import "github.com/klauspost/compress/zstd"
import "github.com/ulikunitz/xz"

import "archive/formats"

func NewReader(compression formats.Compression, r io.Reader) (io.ReadCloser, error) {

	switch compression {
	case formats.None:
		return io.NopCloser(r), nil
	case formats.GzipCompression:
		return gzip.NewReader(r)
	case formats.Bzip2Compression:
		return io.NopCloser(bzip2.NewReader(r)), nil
	case formats.XzCompression:
		reader, err := xz.NewReader(r)
		if err != nil {
			return nil, err
		}
		return io.NopCloser(reader), nil
	case formats.ZstdCompression:
		decoder, err := zstd.NewReader(r)
		if err != nil {
			return nil, err
		}
		return &zstdReadCloser{decoder: decoder}, nil
	case formats.CompressCompression:
		return NewCompressReader(r)
	default:
		return nil, fmt.Errorf("unsupported compression format")
	}

}

func NewWriter(compression formats.Compression, w io.Writer) (io.WriteCloser, error) {

	switch compression {
	case formats.None:
		return nopWriteCloser{writer: w}, nil
	case formats.GzipCompression:
		return gzip.NewWriter(w), nil
	case formats.Bzip2Compression:
		return NewBzip2Writer(w)
	case formats.XzCompression:
		return xz.NewWriter(w)
	case formats.ZstdCompression:
		writer, err := zstd.NewWriter(w)
		if err != nil {
			return nil, err
		}
		return writer, nil
	case formats.CompressCompression:
		return NewCompressWriter(w)
	default:
		return nil, fmt.Errorf("unsupported compression format")
	}

}

type nopWriteCloser struct {
	writer io.Writer
}

func (nop nopWriteCloser) Write(buffer []byte) (int, error) {

	return nop.writer.Write(buffer)

}

func (nop nopWriteCloser) Close() error {

	return nil

}

type zstdReadCloser struct {
	decoder *zstd.Decoder
}

func (reader *zstdReadCloser) Read(buffer []byte) (int, error) {

	return reader.decoder.Read(buffer)

}

func (reader *zstdReadCloser) Close() error {

	reader.decoder.Close()
	return nil

}

// NewTarReader opens a tar reader on top of a compression stream.
func NewTarReader(compression formats.Compression, r io.Reader) (*tar.Reader, io.Closer, error) {

	reader, err := NewReader(compression, r)

	if err != nil {
		return nil, nil, err
	}

	return tar.NewReader(reader), reader, nil

}
