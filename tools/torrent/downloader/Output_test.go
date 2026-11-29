package downloader

import "crypto/sha1"
import "os"
import "path/filepath"
import "testing"
import "torrent/structs"

func multiFileTorrent(data []byte, pieceLength int64, files []structs.TorrentFile) *structs.Torrent {

	pieceCount := (len(data) + int(pieceLength) - 1) / int(pieceLength)
	pieces := make([]byte, 0, pieceCount*20)

	for index := 0; index < pieceCount; index++ {

		start := index * int(pieceLength)
		end := start + int(pieceLength)

		if end > len(data) {
			end = len(data)
		}

		hash := sha1.Sum(data[start:end])
		pieces = append(pieces, hash[:]...)

	}

	offset := int64(0)

	for index := range files {
		files[index].Offset = offset
		offset += files[index].Length
	}

	return &structs.Torrent{
		Info: structs.Info{
			Name:        "example",
			PieceLength: pieceLength,
			Pieces:      pieces,
			Length:      int64(len(data)),
			SingleFile:  false,
			Files:       files,
		},
	}

}

func TestOutputWriteAndVerify(t *testing.T) {

	data := []byte("0123456789")
	torrent := testTorrent(data, 4)
	directory := t.TempDir()

	output, err := OpenOutput(torrent, directory, false)

	if err != nil {
		t.Fatal(err)
	}

	for index := 0; index < torrent.PieceCount(); index++ {

		start := index * int(torrent.Info.PieceLength)
		end := start + int(torrent.PieceSize(index))

		if err := output.WritePiece(index, data[start:end]); err != nil {
			t.Fatal(err)
		}

	}

	if err := output.Close(true); err != nil {
		t.Fatal(err)
	}

	written, err := os.ReadFile(filepath.Join(directory, "test.bin"))

	if err != nil {
		t.Fatal(err)
	}

	if string(written) != string(data) {
		t.Fatalf("unexpected file contents: %q", string(written))
	}

	manager, err := NewPieceManager(torrent)

	if err != nil {
		t.Fatal(err)
	}

	resumed, err := OpenOutput(torrent, directory, false)

	if err != nil {
		t.Fatal(err)
	}

	if err := resumed.Verify(manager, nil); err != nil {
		t.Fatal(err)
	}

	if err := resumed.Close(false); err != nil {
		t.Fatal(err)
	}

	if !manager.IsComplete() {
		t.Fatalf("resume verification did not complete all pieces: %d/%d", manager.Completed(), manager.Total())
	}

}

func TestOutputMultiFileSpanningPiece(t *testing.T) {

	data := []byte("0123456789")
	torrent := multiFileTorrent(data, 8, []structs.TorrentFile{
		{Path: []string{"a.bin"}, Length: 5},
		{Path: []string{"sub", "b.bin"}, Length: 5},
	})

	directory := t.TempDir()

	output, err := OpenOutput(torrent, directory, false)

	if err != nil {
		t.Fatal(err)
	}

	for index := 0; index < torrent.PieceCount(); index++ {

		start := index * int(torrent.Info.PieceLength)
		end := start + int(torrent.PieceSize(index))

		if err := output.WritePiece(index, data[start:end]); err != nil {
			t.Fatal(err)
		}

	}

	if err := output.Close(true); err != nil {
		t.Fatal(err)
	}

	first, err := os.ReadFile(filepath.Join(directory, "example", "a.bin"))

	if err != nil {
		t.Fatal(err)
	}

	second, err := os.ReadFile(filepath.Join(directory, "example", "sub", "b.bin"))

	if err != nil {
		t.Fatal(err)
	}

	if string(first) != "01234" || string(second) != "56789" {
		t.Fatalf("unexpected file contents: %q %q", string(first), string(second))
	}

}

func TestOutputPaddingFile(t *testing.T) {

	data := []byte("PADDdata") // 8 bytes: 4 padding bytes + 4 real bytes
	torrent := multiFileTorrent(data, 8, []structs.TorrentFile{
		{Path: []string{".pad", "4"}, Length: 4, Padding: true, Attr: "p"},
		{Path: []string{"real.bin"}, Length: 4},
	})

	directory := t.TempDir()

	output, err := OpenOutput(torrent, directory, false)

	if err != nil {
		t.Fatal(err)
	}

	if err := output.WritePiece(0, data); err != nil {
		t.Fatal(err)
	}

	if err := output.Close(true); err != nil {
		t.Fatal(err)
	}

	if _, err := os.Stat(filepath.Join(directory, "example", ".pad", "4")); !os.IsNotExist(err) {
		t.Fatalf("padding file should not exist: %v", err)
	}

	written, err := os.ReadFile(filepath.Join(directory, "example", "real.bin"))

	if err != nil {
		t.Fatal(err)
	}

	if string(written) != "data" {
		t.Fatalf("unexpected padding file contents: %q", string(written))
	}

}

func TestOutputRejectsTraversal(t *testing.T) {

	torrent := multiFileTorrent([]byte("1234"), 4, []structs.TorrentFile{
		{Path: []string{".."}, Length: 4},
	})

	if _, err := OpenOutput(torrent, t.TempDir(), false); err == nil {
		t.Fatal("expected path traversal to be rejected")
	}

}

func TestOutputRejectsLargerExistingFile(t *testing.T) {

	data := []byte("1234")
	torrent := testTorrent(data, 4)
	directory := t.TempDir()
	path := filepath.Join(directory, "test.bin")

	if err := os.WriteFile(path, []byte("12345678"), 0644); err != nil {
		t.Fatal(err)
	}

	if _, err := OpenOutput(torrent, directory, false); err == nil {
		t.Fatal("expected larger existing file to be rejected")
	}

	output, err := OpenOutput(torrent, directory, true)

	if err != nil {
		t.Fatal(err)
	}

	if err := output.Close(false); err != nil {
		t.Fatal(err)
	}

	stat, err := os.Stat(path)

	if err != nil {
		t.Fatal(err)
	}

	if stat.Size() != 4 {
		t.Fatalf("expected truncated file size 4, got %d", stat.Size())
	}

}
