package peer

import "context"
import "crypto/sha1"
import "errors"
import "net"
import "testing"
import "time"
import "torrent/parsers/bencode"

func metadataBytes(length int) []byte {

	result := make([]byte, length)

	for index := 0; index < length; index++ {
		result[index] = byte((index*37 + 11) % 251)
	}

	return result

}

func runMetadataPeer(connection net.Conn, infoHash [20]byte, metadata []byte, utMetadataID byte, sendRequest bool) error {

	defer connection.Close()

	handshake, err := ReadHandshake(connection)

	if err != nil {
		return err
	}

	if handshake.InfoHash != infoHash {
		return errors.New("unexpected info hash from client")
	}

	responseHandshake := NewHandshake(infoHash, [20]byte{1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15, 16, 17, 18, 19, 20})

	if err := responseHandshake.Write(connection); err != nil {
		return err
	}

	extended, err := ReadMessage(connection)

	if err != nil {
		return err
	}

	if extended.ID != MsgExtended || len(extended.Payload) == 0 || extended.Payload[0] != 0 {
		return errors.New("expected extended handshake")
	}

	interested, err := ReadMessage(connection)

	if err != nil {
		return err
	}

	if interested.ID != MsgInterested {
		return errors.New("expected interested message")
	}

	extendedHandshake := bencode.NewDict()
	extensions := bencode.NewDict()
	extensions.Set("ut_metadata", bencode.NewInteger(int64(utMetadataID)))
	extendedHandshake.Set("m", extensions)
	extendedHandshake.Set("metadata_size", bencode.NewInteger(int64(len(metadata))))

	extendedData, err := extendedHandshake.Encode()

	if err != nil {
		return err
	}

	if err := WriteMessage(connection, MsgExtended, append([]byte{0}, extendedData...)); err != nil {
		return err
	}

	if sendRequest {
		if err := WriteMessage(connection, MsgRequest, make([]byte, 12)); err != nil {
			return err
		}
	}

	pieceCount := (len(metadata) + MetadataPieceSize - 1) / MetadataPieceSize
	responded := make([]bool, pieceCount)
	respondedCount := 0

	for respondedCount < pieceCount {

		message, err := ReadMessage(connection)

		if err != nil {
			return err
		}

		if message.ID == MsgPiece {
			return errors.New("client uploaded a piece despite leech-only mode")
		}

		if message.ID != MsgExtended || len(message.Payload) == 0 || message.Payload[0] != utMetadataID {
			continue
		}

		header, _, err := bencode.DecodePrefix(message.Payload[1:])

		if err != nil {
			return err
		}

		messageType, err := header.Get("msg_type").AsInt()

		if err != nil || messageType != 0 {
			continue
		}

		pieceValue, err := header.Get("piece").AsInt()

		if err != nil {
			return err
		}

		piece := int(pieceValue)

		if piece < 0 || piece >= pieceCount {
			return errors.New("invalid piece request")
		}

		start := piece * MetadataPieceSize
		end := start + MetadataPieceSize

		if end > len(metadata) {
			end = len(metadata)
		}

		responseHeader := bencode.NewDict()
		responseHeader.Set("msg_type", bencode.NewInteger(1))
		responseHeader.Set("piece", bencode.NewInteger(int64(piece)))
		responseHeader.Set("total_size", bencode.NewInteger(int64(len(metadata))))

		responseHeaderData, err := responseHeader.Encode()

		if err != nil {
			return err
		}

		response := append([]byte{LocalMetadataID}, responseHeaderData...)
		response = append(response, metadata[start:end]...)

		if err := WriteMessage(connection, MsgExtended, response); err != nil {
			return err
		}

		if !responded[piece] {
			responded[piece] = true
			respondedCount++
		}

	}

	return nil

}

func TestFetchMetadata(t *testing.T) {

	metadata := metadataBytes(40000)
	infoHash := sha1.Sum(metadata)

	listener, err := net.Listen("tcp", "127.0.0.1:0")

	if err != nil {
		t.Fatal(err)
	}

	defer listener.Close()

	serverError := make(chan error, 1)

	go func() {

		connection, err := listener.Accept()

		if err != nil {
			serverError <- err
			return
		}

		serverError <- runMetadataPeer(connection, infoHash, metadata, 3, true)

	}()

	connection, err := net.Dial("tcp", listener.Addr().String())

	if err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	var progressDone int
	var progressTotal int

	result, err := FetchMetadata(ctx, connection, infoHash, [20]byte{9, 9, 9}, MaxMetadataSize, func(done int, total int) {
		progressDone = done
		progressTotal = total
	})

	if err != nil {
		t.Fatal(err)
	}

	if err := <-serverError; err != nil {
		t.Fatal(err)
	}

	if string(result) != string(metadata) {
		t.Fatal("metadata mismatch")
	}

	if progressTotal != 3 || progressDone != 3 {
		t.Fatalf("unexpected progress: %d/%d", progressDone, progressTotal)
	}

}

func TestFetchMetadataHashMismatch(t *testing.T) {

	metadata := metadataBytes(20000)
	infoHash := sha1.Sum(metadataBytes(20000))
	infoHash[0] ^= 0xff

	listener, err := net.Listen("tcp", "127.0.0.1:0")

	if err != nil {
		t.Fatal(err)
	}

	defer listener.Close()

	go func() {

		connection, err := listener.Accept()

		if err != nil {
			return
		}

		runMetadataPeer(connection, infoHash, metadata, 3, false)

	}()

	connection, err := net.Dial("tcp", listener.Addr().String())

	if err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	if _, err := FetchMetadata(ctx, connection, infoHash, [20]byte{9, 9, 9}, MaxMetadataSize, nil); err == nil {
		t.Fatal("expected hash mismatch error")
	}

}

func TestFetchMetadataRejectsMissingExtensionSupport(t *testing.T) {

	infoHash := sha1.Sum(metadataBytes(20))

	listener, err := net.Listen("tcp", "127.0.0.1:0")

	if err != nil {
		t.Fatal(err)
	}

	defer listener.Close()

	go func() {

		connection, err := listener.Accept()

		if err != nil {
			return
		}

		defer connection.Close()

		if _, err := ReadHandshake(connection); err != nil {
			return
		}

		handshake := &Handshake{InfoHash: infoHash}
		handshake.Write(connection)

	}()

	connection, err := net.Dial("tcp", listener.Addr().String())

	if err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	if _, err := FetchMetadata(ctx, connection, infoHash, [20]byte{9, 9, 9}, MaxMetadataSize, nil); err == nil {
		t.Fatal("expected extension support error")
	}

}
