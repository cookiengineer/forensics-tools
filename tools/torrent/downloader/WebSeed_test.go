package downloader

import "bytes"
import "context"
import "net/http"
import "net/http/httptest"
import "testing"
import "time"
import "torrent/structs"

func TestWebSeedSingleFileWithRange(t *testing.T) {

	data := []byte("0123456789")
	torrent := testTorrent(data, 4)

	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {

		if request.URL.Path != "/test.bin" {
			http.NotFound(writer, request)
			return
		}

		http.ServeContent(writer, request, "test.bin", time.Time{}, bytes.NewReader(data))

	}))

	defer server.Close()

	webSeed := NewWebSeed(torrent, []string{server.URL + "/"}, 5*time.Second)

	piece, err := webSeed.DownloadPiece(context.Background(), 0)

	if err != nil {
		t.Fatal(err)
	}

	if string(piece) != "0123" {
		t.Fatalf("unexpected first piece: %q", string(piece))
	}

	piece, err = webSeed.DownloadPiece(context.Background(), 2)

	if err != nil {
		t.Fatal(err)
	}

	if string(piece) != "89" {
		t.Fatalf("unexpected last piece: %q", string(piece))
	}

}

func TestWebSeedMultiFileSpanningPiece(t *testing.T) {

	data := []byte("0123456789")

	torrent := multiFileTorrent(data, 8, []structs.TorrentFile{
		{Path: []string{"a.bin"}, Length: 5},
		{Path: []string{"sub", "b.bin"}, Length: 5},
	})

	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {

		switch request.URL.Path {

		case "/seed/a.bin":
			http.ServeContent(writer, request, "a.bin", time.Time{}, bytes.NewReader(data[0:5]))

		case "/seed/sub/b.bin":
			http.ServeContent(writer, request, "b.bin", time.Time{}, bytes.NewReader(data[5:10]))

		default:
			http.NotFound(writer, request)

		}

	}))

	defer server.Close()

	webSeed := NewWebSeed(torrent, []string{server.URL + "/seed/"}, 5*time.Second)

	piece, err := webSeed.DownloadPiece(context.Background(), 0)

	if err != nil {
		t.Fatal(err)
	}

	if string(piece) != "01234567" {
		t.Fatalf("unexpected spanning piece: %q", string(piece))
	}

	piece, err = webSeed.DownloadPiece(context.Background(), 1)

	if err != nil {
		t.Fatal(err)
	}

	if string(piece) != "89" {
		t.Fatalf("unexpected final piece: %q", string(piece))
	}

}

func TestWebSeedFallbackURL(t *testing.T) {

	data := []byte("0123456789")
	torrent := testTorrent(data, 10)

	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {

		if request.URL.Path != "/seed/test.bin" {
			http.NotFound(writer, request)
			return
		}

		http.ServeContent(writer, request, "test.bin", time.Time{}, bytes.NewReader(data))

	}))

	defer server.Close()

	webSeed := NewWebSeed(torrent, []string{
		server.URL + "/missing/",
		server.URL + "/seed/",
	}, 5*time.Second)

	piece, err := webSeed.DownloadPiece(context.Background(), 0)

	if err != nil {
		t.Fatal(err)
	}

	if string(piece) != string(data) {
		t.Fatalf("unexpected piece: %q", string(piece))
	}

}
