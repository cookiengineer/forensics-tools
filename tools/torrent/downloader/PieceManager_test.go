package downloader

import "crypto/sha1"
import "testing"
import "torrent/structs"

func testTorrent(data []byte, pieceLength int64) *structs.Torrent {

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

	name := "test.bin"

	return &structs.Torrent{
		Info: structs.Info{
			Name:        name,
			PieceLength: pieceLength,
			Pieces:      pieces,
			Length:      int64(len(data)),
			SingleFile:  true,
			Files: []structs.TorrentFile{{
				Path:   []string{name},
				Length: int64(len(data)),
				Offset: 0,
			}},
		},
	}

}

func TestPieceManagerLifecycle(t *testing.T) {

	data := make([]byte, 2*BlockSize+100)

	for index := range data {
		data[index] = byte(index)
	}

	torrent := testTorrent(data, int64(2*BlockSize))
	manager, err := NewPieceManager(torrent)

	if err != nil {
		t.Fatal(err)
	}

	if manager.Total() != 2 || manager.Missing() != 2 {
		t.Fatalf("unexpected piece counts: total=%d missing=%d", manager.Total(), manager.Missing())
	}

	piece, ok := manager.NextPiece("peer-a", func(index int) bool { return true })

	if !ok || piece.Index != 0 {
		t.Fatalf("unexpected piece assignment: %#v", piece)
	}

	if _, ok := manager.NextPiece("peer-b", func(index int) bool { return true }); !ok {
		t.Fatal("expected second piece assignment")
	}

	requests := manager.NextBlocks("peer-a", 0, 1)

	if len(requests) != 1 || requests[0].Begin != 0 || requests[0].Length != BlockSize {
		t.Fatalf("unexpected block requests: %#v", requests)
	}

	complete, pieceData, err := manager.OnBlock("peer-a", 0, 0, data[0:BlockSize])

	if err != nil {
		t.Fatal(err)
	}

	if complete || len(pieceData) != 2*BlockSize {
		t.Fatalf("unexpected first block result: complete=%v length=%d", complete, len(pieceData))
	}

	if err := manager.MarkVerified(0); err != nil {
		t.Fatal(err)
	}

	if manager.Completed() != 1 || manager.CompletedBytes() != int64(2*BlockSize) {
		t.Fatalf("unexpected completion state: %d %d", manager.Completed(), manager.CompletedBytes())
	}

	manager.ReleaseOwner("peer-b")

	if manager.Missing() != 1 {
		t.Fatalf("unexpected missing count after release: %d", manager.Missing())
	}

}

func TestPieceManagerCompletePiece(t *testing.T) {

	data := make([]byte, BlockSize+100)

	for index := range data {
		data[index] = byte(index)
	}

	manager, err := NewPieceManager(testTorrent(data, int64(BlockSize+100)))

	if err != nil {
		t.Fatal(err)
	}

	piece, ok := manager.NextPiece("peer-a", nil)

	if !ok || piece.Index != 0 {
		t.Fatalf("unexpected piece: %#v", piece)
	}

	requests := manager.NextBlocks("peer-a", 0, 16)

	if len(requests) != 2 {
		t.Fatalf("unexpected request count: %d", len(requests))
	}

	for _, request := range requests {

		complete, pieceData, err := manager.OnBlock("peer-a", 0, request.Begin, data[request.Begin:request.Begin+request.Length])

		if err != nil {
			t.Fatal(err)
		}

		if request.Begin+request.Length == len(data) {

			if !complete {
				t.Fatal("piece should be complete")
			}

			if string(pieceData) != string(data) {
				t.Fatal("piece data mismatch")
			}

		}

	}

	if err := manager.MarkVerified(0); err != nil {
		t.Fatal(err)
	}

	if !manager.IsComplete() {
		t.Fatal("manager should be complete")
	}

}

func TestPieceManagerMissingPieces(t *testing.T) {

	data := make([]byte, 2*BlockSize)
	manager, err := NewPieceManager(testTorrent(data, int64(BlockSize)))

	if err != nil {
		t.Fatal(err)
	}

	if len(manager.MissingPieces()) != 2 {
		t.Fatalf("unexpected missing pieces: %#v", manager.MissingPieces())
	}

	if _, ok := manager.NextPiece("peer-a", nil); !ok {
		t.Fatal("expected piece")
	}

	missing := manager.MissingPieces()

	if len(missing) != 1 || missing[0].Index != 1 {
		t.Fatalf("unexpected missing pieces after assignment: %#v", missing)
	}

}
