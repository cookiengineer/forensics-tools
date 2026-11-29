package downloader

import "bytes"
import "context"
import "encoding/binary"
import "errors"
import "fmt"
import "net"
import "net/http"
import "net/http/httptest"
import "os"
import "path/filepath"
import "strconv"
import "sync"
import "testing"
import "time"
import "torrent/parsers/bencode"
import "torrent/peer"
import "torrent/progress"
import "torrent/structs"

func runFakePeer(listener net.Listener, torrent *structs.Torrent, data []byte) error {

	connection, err := listener.Accept()

	if err != nil {
		return err
	}

	defer connection.Close()

	connection.SetDeadline(time.Now().Add(10 * time.Second))

	handshake, err := peer.ReadHandshake(connection)

	if err != nil {
		return err
	}

	if handshake.InfoHash != torrent.InfoHash {
		return errors.New("client sent an unexpected info hash")
	}

	responseHandshake := peer.NewHandshake(torrent.InfoHash, [20]byte{1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15, 16, 17, 18, 19, 20})

	if err := responseHandshake.Write(connection); err != nil {
		return err
	}

	bitfield := make([]byte, (torrent.PieceCount()+7)/8)

	for index := 0; index < torrent.PieceCount(); index++ {
		bitfield[index/8] |= 0x80 >> uint(index%8)
	}

	if err := peer.WriteMessage(connection, peer.MsgBitfield, bitfield); err != nil {
		return err
	}

	if err := peer.WriteMessage(connection, peer.MsgUnchoke, nil); err != nil {
		return err
	}

	if err := peer.WriteMessage(connection, peer.MsgRequest, make([]byte, 12)); err != nil {
		return err
	}

	sent := 0

	for sent < len(data) {

		message, err := peer.ReadMessage(connection)

		if err != nil {
			return err
		}

		switch message.ID {

		case peer.MsgInterested:
			continue

		case peer.MsgRequest:

			if len(message.Payload) != 12 {
				return errors.New("invalid request payload")
			}

			index := int(binary.BigEndian.Uint32(message.Payload[0:4]))
			begin := int(binary.BigEndian.Uint32(message.Payload[4:8]))
			length := int(binary.BigEndian.Uint32(message.Payload[8:12]))

			if index != 0 || begin < 0 || length <= 0 || begin+length > len(data) {
				return fmt.Errorf("invalid request: %d %d %d", index, begin, length)
			}

			piecePayload := make([]byte, 8+length)
			binary.BigEndian.PutUint32(piecePayload[0:4], uint32(index))
			binary.BigEndian.PutUint32(piecePayload[4:8], uint32(begin))
			copy(piecePayload[8:], data[begin:begin+length])

			if err := peer.WriteMessage(connection, peer.MsgPiece, piecePayload); err != nil {
				return err
			}

			sent += length

		case peer.MsgBitfield, peer.MsgHave, peer.MsgUnchoke, peer.MsgPiece, peer.MsgExtended:
			return fmt.Errorf("leech-only violation: client sent message type %d", message.ID)

		default:
			continue

		}

	}

	return nil

}

func TestDownloaderPeerSessionIsLeechOnly(t *testing.T) {

	data := make([]byte, 2*BlockSize+100)

	for index := range data {
		data[index] = byte((index * 7) % 251)
	}

	torrent := testTorrent(data, int64(len(data)))
	manager, err := NewPieceManager(torrent)

	if err != nil {
		t.Fatal(err)
	}

	directory := t.TempDir()
	output, err := OpenOutput(torrent, directory, false)

	if err != nil {
		t.Fatal(err)
	}

	downloader, err := New(torrent, nil, nil, Options{
		Dir:     directory,
		Timeout: 5 * time.Second,
	})

	if err != nil {
		t.Fatal(err)
	}

	downloader.Pieces = manager
	downloader.output = output

	var progressOutput bytes.Buffer
	downloader.progress = progress.New("pieces", int64(torrent.PieceCount()), "chunks", torrent.Info.PieceLength)
	downloader.progress.Out = &progressOutput
	downloader.progress.TTY = false

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	downloader.ctx = ctx
	downloader.cancel = cancel
	downloader.done = make(chan struct{})
	downloader.lastProgress = time.Now()

	listener, err := net.Listen("tcp", "127.0.0.1:0")

	if err != nil {
		t.Fatal(err)
	}

	defer listener.Close()

	serverError := make(chan error, 1)

	go func() {
		serverError <- runFakePeer(listener, torrent, data)
	}()

	if err := downloader.runPeerSession(ctx, listener.Addr().String()); err != nil {
		t.Fatal(err)
	}

	if err := <-serverError; err != nil {
		t.Fatal(err)
	}

	if !downloader.Pieces.IsComplete() {
		t.Fatal("piece was not completed")
	}

	if err := output.Close(true); err != nil {
		t.Fatal(err)
	}

	written, err := os.ReadFile(filepath.Join(directory, "test.bin"))

	if err != nil {
		t.Fatal(err)
	}

	if string(written) != string(data) {
		t.Fatal("downloaded file does not match")
	}

}

func TestDownloaderRunWithTracker(t *testing.T) {

	data := make([]byte, 2*BlockSize+100)

	for index := range data {
		data[index] = byte((index * 13) % 251)
	}

	torrent := testTorrent(data, int64(len(data)))
	directory := t.TempDir()

	peerListener, err := net.Listen("tcp", "127.0.0.1:0")

	if err != nil {
		t.Fatal(err)
	}

	defer peerListener.Close()

	host, portText, err := net.SplitHostPort(peerListener.Addr().String())

	if err != nil {
		t.Fatal(err)
	}

	ip := net.ParseIP(host).To4()

	if ip == nil {
		t.Fatal("expected an IPv4 listener")
	}

	port, err := strconv.Atoi(portText)

	if err != nil {
		t.Fatal(err)
	}

	compactPeer := []byte{ip[0], ip[1], ip[2], ip[3], byte(port >> 8), byte(port)}

	var eventsMutex sync.Mutex
	events := make([]string, 0)

	trackerServer := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {

		eventsMutex.Lock()
		events = append(events, request.URL.Query().Get("event"))
		eventsMutex.Unlock()

		response := bencode.NewDict()
		response.Set("interval", bencode.NewInteger(60))
		response.Set("peers", bencode.NewBytes(compactPeer))

		encoded, err := response.Encode()

		if err != nil {
			http.Error(writer, err.Error(), http.StatusInternalServerError)
			return
		}

		writer.Write(encoded)

	}))

	defer trackerServer.Close()

	serverError := make(chan error, 1)

	go func() {
		serverError <- runFakePeer(peerListener, torrent, data)
	}()

	downloader, err := New(torrent, []string{trackerServer.URL}, nil, Options{
		Dir:      directory,
		Timeout:  5 * time.Second,
		MaxPeers: 1,
		PeerID:   [20]byte{1, 2, 3, 4, 5, 6, 7, 8, 9, 10},
	})

	if err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	if err := downloader.Run(ctx); err != nil {
		t.Fatal(err)
	}

	if err := <-serverError; err != nil {
		t.Fatal(err)
	}

	written, err := os.ReadFile(filepath.Join(directory, "test.bin"))

	if err != nil {
		t.Fatal(err)
	}

	if string(written) != string(data) {
		t.Fatal("downloaded file does not match")
	}

	eventsMutex.Lock()
	defer eventsMutex.Unlock()

	seen := make(map[string]bool)

	for _, event := range events {
		seen[event] = true
	}

	if !seen["started"] || !seen["completed"] || !seen["stopped"] {
		t.Fatalf("missing tracker events: %#v", events)
	}

}
