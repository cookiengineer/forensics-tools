package main

import "context"
import "net/http"
import "net/http/httptest"
import "os"
import "path/filepath"
import "strings"
import "testing"
import "time"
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

func TestIsHTTPURL(t *testing.T) {

	valid := []string{"http://example.com/file", "https://example.com/file", "HTTPS://example.com/file"}

	for _, value := range valid {
		if !isHTTPURL(value) {
			t.Fatalf("expected HTTP URL: %q", value)
		}
	}

	invalid := []string{"ftp://example.com/file", "magnet:?xt=urn:btih:abc", "/tmp/file.torrent"}

	for _, value := range invalid {
		if isHTTPURL(value) {
			t.Fatalf("unexpected HTTP URL: %q", value)
		}
	}

}

func TestRunRejectsUnsupportedURLScheme(t *testing.T) {

	err := run(context.Background(), "ftp://example.com/file.torrent", options{
		Directory:         t.TempDir(),
		NoDefaultTrackers: true,
		Timeout:           5 * time.Second,
	})

	if err == nil || !strings.Contains(err.Error(), "unsupported URL scheme") {
		t.Fatalf("expected unsupported URL scheme error, got %v", err)
	}

}

func TestFetchTorrentURL(t *testing.T) {

	data := testTorrentData(t, "test.bin", 4, 4)

	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {

		writer.Header().Set("Content-Type", "application/x-bittorrent")
		writer.Write(data)

	}))

	defer server.Close()

	directory := t.TempDir()

	torrent, path, downloaded, err := fetchTorrentURL(context.Background(), server.URL+"/download-url", directory, false, 5*time.Second)

	if err != nil {
		t.Fatal(err)
	}

	expected, err := structs.ParseTorrent(data)

	if err != nil {
		t.Fatal(err)
	}

	if torrent.InfoHash != expected.InfoHash {
		t.Fatal("downloaded torrent has an unexpected info hash")
	}

	if string(downloaded) != string(data) {
		t.Fatal("downloaded torrent bytes do not match")
	}

	if path != filepath.Join(directory, "test.bin.torrent") {
		t.Fatalf("unexpected torrent path: %s", path)
	}

	written, err := os.ReadFile(path)

	if err != nil {
		t.Fatal(err)
	}

	if string(written) != string(data) {
		t.Fatal("saved torrent bytes do not match")
	}

}

func TestFetchTorrentURLRejectsInvalidTorrent(t *testing.T) {

	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		writer.Header().Set("Content-Type", "text/html")
		writer.Write([]byte("<html>not a torrent</html>"))
	}))

	defer server.Close()

	directory := t.TempDir()

	if _, _, _, err := fetchTorrentURL(context.Background(), server.URL+"/download-url", directory, false, 5*time.Second); err == nil {
		t.Fatal("expected invalid torrent error")
	}

	entries, err := os.ReadDir(directory)

	if err != nil {
		t.Fatal(err)
	}

	for _, entry := range entries {
		if strings.HasSuffix(entry.Name(), ".torrent") || strings.HasSuffix(entry.Name(), ".part") {
			t.Fatalf("temporary or invalid torrent file was left behind: %s", entry.Name())
		}
	}

}

func TestFetchTorrentURLHTTPStatus(t *testing.T) {

	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		http.Error(writer, "not found", http.StatusNotFound)
	}))

	defer server.Close()

	if _, _, _, err := fetchTorrentURL(context.Background(), server.URL+"/missing.torrent", t.TempDir(), false, 5*time.Second); err == nil {
		t.Fatal("expected HTTP status error")
	}

}

func TestFetchTorrentURLCollision(t *testing.T) {

	firstData := testTorrentData(t, "test.bin", 4, 4)
	secondData := testTorrentData(t, "test.bin", 8, 8)

	firstServer := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		writer.Write(firstData)
	}))

	defer firstServer.Close()

	secondServer := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		writer.Write(secondData)
	}))

	defer secondServer.Close()

	directory := t.TempDir()

	_, path, _, err := fetchTorrentURL(context.Background(), firstServer.URL+"/first.torrent", directory, false, 5*time.Second)

	if err != nil {
		t.Fatal(err)
	}

	if _, _, _, err := fetchTorrentURL(context.Background(), secondServer.URL+"/second.torrent", directory, false, 5*time.Second); err == nil {
		t.Fatal("expected collision error")
	}

	original, err := os.ReadFile(path)

	if err != nil {
		t.Fatal(err)
	}

	if string(original) != string(firstData) {
		t.Fatal("collision overwrote the original torrent file")
	}

	_, forcedPath, forcedData, err := fetchTorrentURL(context.Background(), secondServer.URL+"/second.torrent", directory, true, 5*time.Second)

	if err != nil {
		t.Fatal(err)
	}

	if forcedPath != path {
		t.Fatalf("unexpected forced path: %s", forcedPath)
	}

	if string(forcedData) != string(secondData) {
		t.Fatal("forced download returned unexpected bytes")
	}

	written, err := os.ReadFile(forcedPath)

	if err != nil {
		t.Fatal(err)
	}

	if string(written) != string(secondData) {
		t.Fatal("forced download did not overwrite the torrent file")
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
