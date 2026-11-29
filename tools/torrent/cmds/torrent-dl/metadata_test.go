package main

import "context"
import "crypto/sha1"
import "errors"
import "net"
import "net/http"
import "net/http/httptest"
import "strconv"
import "testing"
import "time"
import "torrent/parsers/bencode"
import "torrent/peer"

func serveMetadataPeer(listener net.Listener, infoHash [20]byte, metadata []byte) error {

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

	if handshake.InfoHash != infoHash {
		return errors.New("unexpected info hash")
	}

	responseHandshake := peer.NewHandshake(infoHash, [20]byte{1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15, 16, 17, 18, 19, 20})

	if err := responseHandshake.Write(connection); err != nil {
		return err
	}

	extendedHandshakeMessage, err := peer.ReadMessage(connection)

	if err != nil {
		return err
	}

	if extendedHandshakeMessage.ID != peer.MsgExtended || len(extendedHandshakeMessage.Payload) == 0 || extendedHandshakeMessage.Payload[0] != 0 {
		return errors.New("expected extended handshake")
	}

	interested, err := peer.ReadMessage(connection)

	if err != nil {
		return err
	}

	if interested.ID != peer.MsgInterested {
		return errors.New("expected interested message")
	}

	utMetadataID := byte(7)

	extendedHandshake := bencode.NewDict()
	extensions := bencode.NewDict()
	extensions.Set("ut_metadata", bencode.NewInteger(int64(utMetadataID)))
	extendedHandshake.Set("m", extensions)
	extendedHandshake.Set("metadata_size", bencode.NewInteger(int64(len(metadata))))

	extendedData, err := extendedHandshake.Encode()

	if err != nil {
		return err
	}

	if err := peer.WriteMessage(connection, peer.MsgExtended, append([]byte{0}, extendedData...)); err != nil {
		return err
	}

	request, err := peer.ReadMessage(connection)

	if err != nil {
		return err
	}

	if request.ID != peer.MsgExtended || len(request.Payload) == 0 || request.Payload[0] != utMetadataID {
		return errors.New("expected metadata request")
	}

	header, _, err := bencode.DecodePrefix(request.Payload[1:])

	if err != nil {
		return err
	}

	messageType, err := header.Get("msg_type").AsInt()

	if err != nil || messageType != 0 {
		return errors.New("expected metadata request message")
	}

	piece, err := header.Get("piece").AsInt()

	if err != nil || piece != 0 {
		return errors.New("unexpected metadata piece")
	}

	responseHeader := bencode.NewDict()
	responseHeader.Set("msg_type", bencode.NewInteger(1))
	responseHeader.Set("piece", bencode.NewInteger(0))
	responseHeader.Set("total_size", bencode.NewInteger(int64(len(metadata))))

	responseHeaderData, err := responseHeader.Encode()

	if err != nil {
		return err
	}

	response := append([]byte{peer.LocalMetadataID}, responseHeaderData...)
	response = append(response, metadata...)

	return peer.WriteMessage(connection, peer.MsgExtended, response)

}

func TestFetchMagnetMetadata(t *testing.T) {

	info := bencode.NewDict()
	info.Set("name", bencode.NewString("test.bin"))
	info.Set("length", bencode.NewInteger(4))
	info.Set("piece length", bencode.NewInteger(4))
	info.Set("pieces", bencode.NewBytes(make([]byte, 20)))

	metadata, err := info.Encode()

	if err != nil {
		t.Fatal(err)
	}

	infoHash := sha1.Sum(metadata)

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
		t.Fatal("expected IPv4 listener")
	}

	port, err := strconv.Atoi(portText)

	if err != nil {
		t.Fatal(err)
	}

	compactPeer := []byte{ip[0], ip[1], ip[2], ip[3], byte(port >> 8), byte(port)}

	trackerServer := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {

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
		serverError <- serveMetadataPeer(peerListener, infoHash, metadata)
	}()

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	result, err := fetchMagnetMetadata(ctx, infoHash, []string{trackerServer.URL}, [20]byte{1, 2, 3}, options{
		Timeout: 5 * time.Second,
		Port:    6881,
	})

	if err != nil {
		t.Fatal(err)
	}

	if err := <-serverError; err != nil {
		t.Fatal(err)
	}

	if string(result) != string(metadata) {
		t.Fatal("fetched metadata does not match")
	}

}
