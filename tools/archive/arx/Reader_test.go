package arx

import "bytes"
import "fmt"
import "io"
import "testing"

func member(name string, data []byte) []byte {

	var buffer bytes.Buffer

	buffer.WriteString(fmt.Sprintf("%-16s", name))
	buffer.WriteString(fmt.Sprintf("%-12s", "0"))
	buffer.WriteString(fmt.Sprintf("%-6s", "0"))
	buffer.WriteString(fmt.Sprintf("%-6s", "0"))
	buffer.WriteString(fmt.Sprintf("%-8s", "100644"))
	buffer.WriteString(fmt.Sprintf("%-10s", fmt.Sprintf("%d", len(data))))
	buffer.WriteString("`\n")
	buffer.Write(data)

	if len(data)%2 != 0 {
		buffer.WriteByte('\n')
	}

	return buffer.Bytes()

}

func TestReader(t *testing.T) {

	var buffer bytes.Buffer

	buffer.WriteString(globalMagic)
	buffer.Write(member("debian-binary/", []byte("2.0\n")))
	buffer.Write(member("control.tar.gz/", []byte("control")))
	buffer.Write(member("data.tar.gz/", []byte("data")))

	data := buffer.Bytes()
	reader, err := NewReader(bytes.NewReader(data), int64(len(data)))

	if err != nil {
		t.Fatal(err)
	}

	expected := []string{"debian-binary", "control.tar.gz", "data.tar.gz"}

	for _, name := range expected {

		entry, err := reader.Next()

		if err != nil {
			t.Fatal(err)
		}

		if entry.Name != name {
			t.Fatalf("unexpected member name: %q", entry.Name)
		}

		content, err := io.ReadAll(entry.Open(bytes.NewReader(data)))

		if err != nil {
			t.Fatal(err)
		}

		if len(content) == 0 {
			t.Fatalf("member %q has no content", name)
		}

	}

	if _, err := reader.Next(); err != io.EOF {
		t.Fatalf("expected EOF, got %v", err)
	}

}
