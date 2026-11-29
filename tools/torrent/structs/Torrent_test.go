package structs

import "crypto/sha1"
import "encoding/hex"
import "os"
import "strings"
import "testing"
import "torrent/parsers/bencode"

func pieceHashes(count int) []byte {

	result := make([]byte, 0, count*20)

	for index := 0; index < count; index++ {
		for offset := 0; offset < 20; offset++ {
			result = append(result, byte(index+offset))
		}
	}

	return result

}

func buildTorrentData(t *testing.T, info *bencode.Value, trackers []string) []byte {

	t.Helper()

	infoData, err := info.Encode()

	if err != nil {
		t.Fatal(err)
	}

	infoValue, err := bencode.Decode(infoData)

	if err != nil {
		t.Fatal(err)
	}

	root := bencode.NewDict()
	root.Set("announce", bencode.NewString("http://announce.example/announce"))

	tiers := make([]*bencode.Value, 0)

	for _, tracker := range trackers {
		tiers = append(tiers, bencode.NewList(bencode.NewString(tracker)))
	}

	if len(tiers) > 0 {
		root.Set("announce-list", bencode.NewList(tiers...))
	}

	root.Set("info", infoValue)

	data, err := root.Encode()

	if err != nil {
		t.Fatal(err)
	}

	return data

}

func singleFileInfo(name string, length int64, pieceLength int64, pieces []byte) *bencode.Value {

	info := bencode.NewDict()
	info.Set("length", bencode.NewInteger(length))
	info.Set("name", bencode.NewString(name))
	info.Set("piece length", bencode.NewInteger(pieceLength))
	info.Set("pieces", bencode.NewBytes(pieces))

	return info

}

func multiFileInfo(name string, pieceLength int64, pieces []byte, files ...*bencode.Value) *bencode.Value {

	info := bencode.NewDict()
	info.Set("name", bencode.NewString(name))
	info.Set("piece length", bencode.NewInteger(pieceLength))
	info.Set("pieces", bencode.NewBytes(pieces))
	info.Set("files", bencode.NewList(files...))

	return info

}

func fileEntry(length int64, attr string, path ...string) *bencode.Value {

	parts := make([]*bencode.Value, 0, len(path))

	for _, part := range path {
		parts = append(parts, bencode.NewString(part))
	}

	value := bencode.NewDict()
	value.Set("length", bencode.NewInteger(length))
	value.Set("path", bencode.NewList(parts...))

	if attr != "" {
		value.Set("attr", bencode.NewString(attr))
	}

	return value

}

func TestParseSingleFileTorrent(t *testing.T) {

	pieces := pieceHashes(3)
	data := buildTorrentData(t, singleFileInfo("test.bin", 10, 4, pieces), []string{
		"udp://tracker.example:1337/announce",
		"http://tracker.example/announce",
	})

	torrent, err := ParseTorrent(data)

	if err != nil {
		t.Fatal(err)
	}

	if torrent.Info.Name != "test.bin" || !torrent.Info.SingleFile {
		t.Fatalf("unexpected info: %#v", torrent.Info)
	}

	if torrent.TotalLength() != 10 || torrent.PieceCount() != 3 {
		t.Fatalf("unexpected length or piece count: %d %d", torrent.TotalLength(), torrent.PieceCount())
	}

	if torrent.PieceSize(0) != 4 || torrent.PieceSize(1) != 4 || torrent.PieceSize(2) != 2 {
		t.Fatalf("unexpected piece sizes")
	}

	if len(torrent.Info.Files) != 1 || torrent.Info.Files[0].Offset != 0 || torrent.Info.Files[0].Length != 10 {
		t.Fatalf("unexpected files: %#v", torrent.Info.Files)
	}

	trackers := torrent.Trackers()

	if len(trackers) != 3 {
		t.Fatalf("unexpected trackers: %#v", trackers)
	}

}

func TestParseMultiFileTorrent(t *testing.T) {

	pieces := pieceHashes(2)
	data := buildTorrentData(t, multiFileInfo(
		"example",
		8,
		pieces,
		fileEntry(5, "", "a.bin"),
		fileEntry(5, "", "sub", "b.bin"),
	), nil)

	torrent, err := ParseTorrent(data)

	if err != nil {
		t.Fatal(err)
	}

	if torrent.Info.SingleFile {
		t.Fatal("multi-file torrent was parsed as single-file")
	}

	if len(torrent.Info.Files) != 2 {
		t.Fatalf("unexpected file count: %d", len(torrent.Info.Files))
	}

	if torrent.Info.Files[0].Offset != 0 || torrent.Info.Files[1].Offset != 5 {
		t.Fatalf("unexpected offsets: %#v", torrent.Info.Files)
	}

	if torrent.Info.Files[1].Path[0] != "sub" || torrent.Info.Files[1].Path[1] != "b.bin" {
		t.Fatalf("unexpected path: %#v", torrent.Info.Files[1].Path)
	}

	relative := torrent.RelativePath(torrent.Info.Files[1])

	if strings.Join(relative, "/") != "example/sub/b.bin" {
		t.Fatalf("unexpected relative path: %#v", relative)
	}

}

func TestParsePaddingAndSymlink(t *testing.T) {

	pieces := pieceHashes(2)
	data := buildTorrentData(t, multiFileInfo(
		"example",
		4,
		pieces,
		fileEntry(4, "p", ".pad", "4"),
		fileEntry(4, "", "a.bin"),
	), nil)

	torrent, err := ParseTorrent(data)

	if err != nil {
		t.Fatal(err)
	}

	if !torrent.Info.Files[0].Padding {
		t.Fatal("padding file was not marked")
	}

	if torrent.Info.Files[1].Padding {
		t.Fatal("normal file was marked as padding")
	}

	pieces = pieceHashes(2)
	data = buildTorrentData(t, multiFileInfo(
		"example",
		4,
		pieces,
		fileEntry(4, "l", "link"),
		fileEntry(4, "", "a.bin"),
	), nil)

	if _, err := ParseTorrent(data); err == nil {
		t.Fatal("expected symlink torrent to be rejected")
	}

}

func TestParseTorrentRejectsPathTraversal(t *testing.T) {

	pieces := pieceHashes(2)
	data := buildTorrentData(t, multiFileInfo(
		"example",
		8,
		pieces,
		fileEntry(4, "", ".."),
		fileEntry(4, "", "a.bin"),
	), nil)

	if _, err := ParseTorrent(data); err == nil {
		t.Fatal("expected path traversal to be rejected")
	}

}

func TestParseTorrentRejectsPieceCountMismatch(t *testing.T) {

	data := buildTorrentData(t, singleFileInfo("test.bin", 10, 4, pieceHashes(2)), nil)

	if _, err := ParseTorrent(data); err == nil {
		t.Fatal("expected piece count mismatch to be rejected")
	}

}

func TestBuildTorrentFile(t *testing.T) {

	info := singleFileInfo("test.bin", 10, 4, pieceHashes(3))
	infoData, err := info.Encode()

	if err != nil {
		t.Fatal(err)
	}

	trackers := []string{
		"udp://tracker.example:1337/announce",
		"http://tracker.example/announce",
	}

	data, err := BuildTorrentFile(infoData, trackers, []string{"https://seed.example/test.bin"})

	if err != nil {
		t.Fatal(err)
	}

	torrent, err := ParseTorrent(data)

	if err != nil {
		t.Fatal(err)
	}

	if torrent.Info.Name != "test.bin" || torrent.TotalLength() != 10 {
		t.Fatalf("unexpected parsed torrent: %#v", torrent.Info)
	}

	if len(torrent.Trackers()) != 2 {
		t.Fatalf("unexpected trackers: %#v", torrent.Trackers())
	}

	if len(torrent.URLList) != 1 || torrent.URLList[0] != "https://seed.example/test.bin" {
		t.Fatalf("unexpected web seeds: %#v", torrent.URLList)
	}

	expectedHash := sha1.Sum(infoData)

	if torrent.InfoHash != expectedHash {
		t.Fatalf("info hash changed when building torrent file")
	}

}

func TestParseTearsOfSteelTorrent(t *testing.T) {

	data, err := os.ReadFile("../testdata/tears_of_steel_1080p.webm.torrent")

	if err != nil {
		t.Fatal(err)
	}

	torrent, err := ParseTorrent(data)

	if err != nil {
		t.Fatal(err)
	}

	if torrent.Info.Name != "tears_of_steel_1080p.webm" {
		t.Fatalf("unexpected name: %q", torrent.Info.Name)
	}

	if hex.EncodeToString(torrent.InfoHash[:]) != "02767050e0be2fd4db9a2ad6c12416ac806ed6ed" {
		t.Fatalf("unexpected info hash: %x", torrent.InfoHash)
	}

	if torrent.TotalLength() != 571346576 {
		t.Fatalf("unexpected total length: %d", torrent.TotalLength())
	}

	if torrent.PieceCount() != 2180 || torrent.Info.PieceLength != 262144 {
		t.Fatalf("unexpected piece metadata: %d pieces of %d bytes", torrent.PieceCount(), torrent.Info.PieceLength)
	}

	if !torrent.Info.SingleFile || len(torrent.Info.Files) != 1 {
		t.Fatalf("unexpected file layout: %#v", torrent.Info.Files)
	}

	if len(torrent.Trackers()) != 4 {
		t.Fatalf("unexpected trackers: %#v", torrent.Trackers())
	}

	if len(torrent.URLList) != 0 {
		t.Fatalf("unexpected web seeds: %#v", torrent.URLList)
	}

	patchedTrackers := append(torrent.Trackers(), "udp://tracker.example:1337/announce")
	patchedData, err := BuildTorrentFile(torrent.RawInfo, patchedTrackers, nil)

	if err != nil {
		t.Fatal(err)
	}

	patched, err := ParseTorrent(patchedData)

	if err != nil {
		t.Fatal(err)
	}

	if patched.InfoHash != torrent.InfoHash {
		t.Fatal("patching trackers changed the info hash")
	}

	if len(patched.Trackers()) != 5 {
		t.Fatalf("unexpected patched trackers: %#v", patched.Trackers())
	}

}

func TestSafeFilenameAndPathValidation(t *testing.T) {

	if SafeFilename("a/b\\c") != "a_b_c" {
		t.Fatalf("unexpected safe filename: %q", SafeFilename("a/b\\c"))
	}

	if SafeFilename("  ..  ") != "" {
		t.Fatalf("expected empty safe filename, got %q", SafeFilename("  ..  "))
	}

	valid := []string{"file.txt", "with space.bin", "ümlaut.mkv"}

	for _, value := range valid {

		if err := ValidatePathComponent(value); err != nil {
			t.Fatalf("unexpected validation error for %q: %v", value, err)
		}

	}

	invalid := []string{"", ".", "..", "a/b", "a\\b", "a\x00b", "a\x01b"}

	for _, value := range invalid {

		if err := ValidatePathComponent(value); err == nil {
			t.Fatalf("expected validation error for %q", value)
		}

	}

}
