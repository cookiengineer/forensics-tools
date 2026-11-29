package crx

import "archive/zip"
import "bytes"
import "encoding/binary"
import "io"
import "testing"

func buildZip(t *testing.T) []byte {

	t.Helper()

	var buffer bytes.Buffer
	writer := zip.NewWriter(&buffer)
	file, err := writer.Create("hello.txt")

	if err != nil {
		t.Fatal(err)
	}

	_, err = file.Write([]byte("hello\n"))

	if err != nil {
		t.Fatal(err)
	}

	err = writer.Close()

	if err != nil {
		t.Fatal(err)
	}

	return buffer.Bytes()

}

func TestParseVersion3(t *testing.T) {

	zip_data := buildZip(t)
	header := []byte("fake-header")

	var buffer bytes.Buffer
	buffer.WriteString(Magic)

	version := make([]byte, 4)
	binary.LittleEndian.PutUint32(version, uint32(Version3))
	buffer.Write(version)

	length := make([]byte, 4)
	binary.LittleEndian.PutUint32(length, uint32(len(header)))
	buffer.Write(length)
	buffer.Write(header)
	buffer.Write(zip_data)

	data := buffer.Bytes()

	payload, err := Parse(bytes.NewReader(data), int64(len(data)))

	if err != nil {
		t.Fatal(err)
	}

	if payload.Version != Version3 {
		t.Fatalf("unexpected version: %d", payload.Version)
	}

	reader := io.NewSectionReader(bytes.NewReader(data), payload.Offset, payload.Size)
	content, err := io.ReadAll(reader)

	if err != nil {
		t.Fatal(err)
	}

	if !bytes.Equal(content, zip_data) {
		t.Fatal("CRX payload does not match the embedded zip data")
	}

}

func TestParseVersion2(t *testing.T) {

	zip_data := buildZip(t)
	public_key := []byte("public-key")
	signature := []byte("signature")

	var buffer bytes.Buffer
	buffer.WriteString(Magic)

	version := make([]byte, 4)
	binary.LittleEndian.PutUint32(version, uint32(Version2))
	buffer.Write(version)

	public_key_length := make([]byte, 4)
	binary.LittleEndian.PutUint32(public_key_length, uint32(len(public_key)))
	buffer.Write(public_key_length)

	signature_length := make([]byte, 4)
	binary.LittleEndian.PutUint32(signature_length, uint32(len(signature)))
	buffer.Write(signature_length)

	buffer.Write(public_key)
	buffer.Write(signature)
	buffer.Write(zip_data)

	data := buffer.Bytes()

	payload, err := Parse(bytes.NewReader(data), int64(len(data)))

	if err != nil {
		t.Fatal(err)
	}

	if payload.Version != Version2 {
		t.Fatalf("unexpected version: %d", payload.Version)
	}

	reader := io.NewSectionReader(bytes.NewReader(data), payload.Offset, payload.Size)
	content, err := io.ReadAll(reader)

	if err != nil {
		t.Fatal(err)
	}

	if !bytes.Equal(content, zip_data) {
		t.Fatal("CRX payload does not match the embedded zip data")
	}

}
