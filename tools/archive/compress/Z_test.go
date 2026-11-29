package compress

import "bytes"
import "encoding/base64"
import "io"
import "strings"
import "testing"

func TestCompressRoundTrip(t *testing.T) {

	payloads := [][]byte{
		[]byte(""),
		[]byte("a"),
		[]byte("hello hello hello world world world\n"),
		[]byte(strings.Repeat("compressible payload 12345 ", 1000)),
	}

	for _, payload := range payloads {

		var compressed bytes.Buffer
		writer, err := NewCompressWriter(&compressed)

		if err != nil {
			t.Fatal(err)
		}

		_, err = writer.Write(payload)

		if err != nil {
			t.Fatal(err)
		}

		err = writer.Close()

		if err != nil {
			t.Fatal(err)
		}

		reader, err := NewCompressReader(bytes.NewReader(compressed.Bytes()))

		if err != nil {
			t.Fatal(err)
		}

		decompressed, err := io.ReadAll(reader)

		if err != nil {
			t.Fatal(err)
		}

		if !bytes.Equal(decompressed, payload) {
			t.Fatalf("round-trip mismatch: got %q, want %q", string(decompressed), string(payload))
		}

	}

}

func TestCompressReader(t *testing.T) {

	encoded := "H52QaMqwYfMGRMCBBQ8SBHHnjRw2ZBg6hCjxIRkF"
	data, err := base64.StdEncoding.DecodeString(encoded)

	if err != nil {
		t.Fatal(err)
	}

	reader, err := NewCompressReader(bytes.NewReader(data))

	if err != nil {
		t.Fatal(err)
	}

	decompressed, err := io.ReadAll(reader)

	if err != nil {
		t.Fatal(err)
	}

	expected := "hello hello hello world world world\n"

	if string(decompressed) != expected {
		t.Fatalf("unexpected decompressed data: %q", string(decompressed))
	}

}
