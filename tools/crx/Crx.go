package crx

import "encoding/binary"
import "errors"
import "fmt"
import "io"

const (
	Magic    = "Cr24"
	Version2 = 2
	Version3 = 3
)

// Payload describes the ZIP payload embedded in a CRX file.
type Payload struct {
	Version int
	Offset  int64
	Size    int64
}

// Parse inspects a CRX file and returns the location of its embedded ZIP data.
// It supports both the CRX2 and CRX3 container layouts.
func Parse(r io.ReaderAt, size int64) (*Payload, error) {

	if size < 12 {
		return nil, errors.New("CRX file is too small")
	}

	header := make([]byte, 16)
	n, err := r.ReadAt(header, 0)

	if err != nil && err != io.EOF {
		return nil, err
	}

	if n < 12 {
		return nil, errors.New("CRX header is truncated")
	}

	if string(header[0:4]) != Magic {
		return nil, errors.New("CRX magic bytes are missing")
	}

	version := int(binary.LittleEndian.Uint32(header[4:8]))

	switch version {
	case Version2:

		if n < 16 {
			return nil, errors.New("CRX2 header is truncated")
		}

		public_key_length := int64(binary.LittleEndian.Uint32(header[8:12]))
		signature_length := int64(binary.LittleEndian.Uint32(header[12:16]))
		offset := int64(16) + public_key_length + signature_length

		if offset > size {
			return nil, errors.New("CRX2 payload offset is outside the file")
		}

		return &Payload{
			Version: version,
			Offset:  offset,
			Size:    size - offset,
		}, nil

	case Version3:

		header_length := int64(binary.LittleEndian.Uint32(header[8:12]))
		offset := int64(12) + header_length

		if offset > size {
			return nil, errors.New("CRX3 payload offset is outside the file")
		}

		return &Payload{
			Version: version,
			Offset:  offset,
			Size:    size - offset,
		}, nil

	default:
		return nil, fmt.Errorf("unsupported CRX version %d", version)
	}

}
