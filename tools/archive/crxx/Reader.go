package crxx

import "archive/zip"
import "io"

import "crx"

// Open returns a zip reader for the payload embedded in a CRX file.
func Open(reader io.ReaderAt, size int64) (*zip.Reader, *crx.Payload, error) {

	payload, err := crx.Parse(reader, size)

	if err != nil {
		return nil, nil, err
	}

	section := io.NewSectionReader(reader, payload.Offset, payload.Size)
	zip_reader, err := zip.NewReader(section, payload.Size)

	if err != nil {
		return nil, payload, err
	}

	return zip_reader, payload, nil

}
