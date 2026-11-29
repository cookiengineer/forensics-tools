package main

import "os"
import "path/filepath"
import "strings"
import "testing"
import "torrent/parsers/bencode"
import "torrent/structs"

func testTorrentData(t *testing.T, name string, length int64, pieceLength int64) []byte {

	t.Helper()

	pieceCount := int((length + pieceLength - 1) / pieceLength)
	pieces := make([]byte, pieceCount*20)

	info := bencode.NewDict()
	info.Set("name", bencode.NewString(name))
	info.Set("length", bencode.NewInteger(length))
	info.Set("piece length", bencode.NewInteger(pieceLength))
	info.Set("pieces", bencode.NewBytes(pieces))

	infoData, err := info.Encode()

	if err != nil {
		t.Fatal(err)
	}

	data, err := structs.BuildTorrentFile(infoData, []string{"http://tracker.example/announce"}, nil)

	if err != nil {
		t.Fatal(err)
	}

	return data

}

func TestMergeStrings(t *testing.T) {

	result := mergeStrings(
		[]string{" a ", "b", ""},
		[]string{"b", "c"},
	)

	if len(result) != 3 || result[0] != "a" || result[1] != "b" || result[2] != "c" {
		t.Fatalf("unexpected merged strings: %#v", result)
	}

}

func TestNewPeerID(t *testing.T) {

	peerID := newPeerID()

	if len(peerID) != 20 {
		t.Fatalf("unexpected peer ID length: %d", len(peerID))
	}

	if !strings.HasPrefix(string(peerID[:]), "-TD0001-") {
		t.Fatalf("unexpected peer ID prefix: %q", string(peerID[:8]))
	}

}

func TestWriteAndFindTorrentFile(t *testing.T) {

	directory := t.TempDir()
	data := testTorrentData(t, "test.bin", 4, 4)

	torrent, err := structs.ParseTorrent(data)

	if err != nil {
		t.Fatal(err)
	}

	path, err := writeTorrentFile(directory, torrent, data, false)

	if err != nil {
		t.Fatal(err)
	}

	if path != filepath.Join(directory, "test.bin.torrent") {
		t.Fatalf("unexpected torrent path: %s", path)
	}

	if _, err := os.Stat(path); err != nil {
		t.Fatal(err)
	}

	foundPath, foundTorrent, err := findMatchingTorrent(directory, torrent.InfoHash)

	if err != nil {
		t.Fatal(err)
	}

	if foundPath != path || foundTorrent == nil || foundTorrent.InfoHash != torrent.InfoHash {
		t.Fatalf("matching torrent was not found")
	}

}

func TestWriteTorrentFileRejectsCollision(t *testing.T) {

	directory := t.TempDir()
	firstData := testTorrentData(t, "test.bin", 4, 4)
	secondData := testTorrentData(t, "test.bin", 8, 8)

	first, err := structs.ParseTorrent(firstData)

	if err != nil {
		t.Fatal(err)
	}

	second, err := structs.ParseTorrent(secondData)

	if err != nil {
		t.Fatal(err)
	}

	if _, err := writeTorrentFile(directory, first, firstData, false); err != nil {
		t.Fatal(err)
	}

	if _, err := writeTorrentFile(directory, second, secondData, false); err == nil {
		t.Fatal("expected collision error")
	}

	path, err := writeTorrentFile(directory, second, secondData, true)

	if err != nil {
		t.Fatal(err)
	}

	written, err := os.ReadFile(path)

	if err != nil {
		t.Fatal(err)
	}

	if string(written) != string(secondData) {
		t.Fatal("forced torrent file was not written")
	}

}
