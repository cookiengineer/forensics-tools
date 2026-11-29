package peer

import "context"
import "crypto/sha1"
import "errors"
import "fmt"
import "net"
import "time"
import "torrent/parsers/bencode"

const MetadataPieceSize = 16 * 1024
const MaxMetadataSize = 16 << 20
const LocalMetadataID byte = 1

type MetadataProgress func(done int, total int)

func FetchMetadata(ctx context.Context, connection net.Conn, infoHash [20]byte, peerID [20]byte, maxSize int64, progress MetadataProgress) ([]byte, error) {

	if ctx == nil {
		ctx = context.Background()
	}

	if connection == nil {
		return nil, errors.New("peer: nil connection")
	}

	if maxSize <= 0 {
		maxSize = MaxMetadataSize
	}

	deadline := time.Now().Add(60 * time.Second)

	if contextDeadline, ok := ctx.Deadline(); ok && contextDeadline.Before(deadline) {
		deadline = contextDeadline
	}

	connection.SetDeadline(deadline)

	cancelled := make(chan struct{})

	go func() {

		select {
		case <-ctx.Done():
			connection.Close()
		case <-cancelled:
		}

	}()

	defer close(cancelled)
	defer connection.Close()

	handshake := NewHandshake(infoHash, peerID)

	if err := handshake.Write(connection); err != nil {
		return nil, fmt.Errorf("peer: cannot send handshake: %w", err)
	}

	remoteHandshake, err := ReadHandshake(connection)

	if err != nil {
		return nil, err
	}

	if remoteHandshake.InfoHash != infoHash {
		return nil, errors.New("peer: handshake info hash mismatch")
	}

	if !remoteHandshake.SupportsExtensions() {
		return nil, errors.New("peer: peer does not support the extension protocol")
	}

	extendedHandshake := bencode.NewDict()
	extensions := bencode.NewDict()

	extensions.Set("ut_metadata", bencode.NewInteger(int64(LocalMetadataID)))
	extendedHandshake.Set("m", extensions)
	extendedHandshake.Set("v", bencode.NewString("torrent-dl/1.0"))

	extendedPayload, err := extendedHandshake.Encode()

	if err != nil {
		return nil, fmt.Errorf("peer: cannot encode extended handshake: %w", err)
	}

	if err := WriteMessage(connection, MsgExtended, append([]byte{0}, extendedPayload...)); err != nil {
		return nil, fmt.Errorf("peer: cannot send extended handshake: %w", err)
	}

	if err := WriteMessage(connection, MsgInterested, nil); err != nil {
		return nil, fmt.Errorf("peer: cannot send interested message: %w", err)
	}

	var utMetadataID byte
	var metadataSize int64

	for {

		setConnectionDeadline(connection, ctx, 60*time.Second)

		message, err := ReadMessage(connection)

		if err != nil {
			return nil, fmt.Errorf("peer: cannot read extended handshake: %w", err)
		}

		if message.ID != MsgExtended || len(message.Payload) == 0 || message.Payload[0] != 0 {
			continue
		}

		value, err := bencode.Decode(message.Payload[1:])

		if err != nil {
			return nil, fmt.Errorf("peer: invalid extended handshake: %w", err)
		}

		if extensionsValue := value.Get("m"); extensionsValue != nil && extensionsValue.Kind == bencode.KindDictionary {

			if metadataValue := extensionsValue.Get("ut_metadata"); metadataValue != nil && metadataValue.Kind == bencode.KindInteger {

				if metadataValue.Int <= 0 || metadataValue.Int > 255 {
					return nil, fmt.Errorf("peer: invalid ut_metadata extension ID %d", metadataValue.Int)
				}

				utMetadataID = byte(metadataValue.Int)

			}

		}

		if sizeValue := value.Get("metadata_size"); sizeValue != nil && sizeValue.Kind == bencode.KindInteger {

			if sizeValue.Int <= 0 {
				return nil, errors.New("peer: invalid metadata size")
			}

			metadataSize = sizeValue.Int

		}

		if utMetadataID == 0 {
			return nil, errors.New("peer: does not support the ut_metadata extension")
		}

		if metadataSize <= 0 {
			return nil, errors.New("peer: did not provide a metadata size")
		}

		break

	}

	if metadataSize > maxSize {
		return nil, fmt.Errorf("peer: metadata size %d exceeds limit %d", metadataSize, maxSize)
	}

	pieceCount := int((metadataSize + MetadataPieceSize - 1) / MetadataPieceSize)

	if pieceCount <= 0 {
		return nil, errors.New("peer: metadata has no pieces")
	}

	if progress != nil {
		progress(0, pieceCount)
	}

	metadata := make([]byte, metadataSize)
	received := make([]bool, pieceCount)
	receivedCount := 0
	nextRequest := 0
	outstanding := 0
	window := 16

	requestPiece := func(index int) error {

		header := bencode.NewDict()
		header.Set("msg_type", bencode.NewInteger(0))
		header.Set("piece", bencode.NewInteger(int64(index)))

		payload, err := header.Encode()

		if err != nil {
			return err
		}

		return WriteMessage(connection, MsgExtended, append([]byte{utMetadataID}, payload...))

	}

	for nextRequest < pieceCount && outstanding < window {

		if err := requestPiece(nextRequest); err != nil {
			return nil, fmt.Errorf("peer: cannot request metadata piece %d: %w", nextRequest, err)
		}

		nextRequest++
		outstanding++

	}

	for receivedCount < pieceCount {

		setConnectionDeadline(connection, ctx, 60*time.Second)

		message, err := ReadMessage(connection)

		if err != nil {
			return nil, fmt.Errorf("peer: metadata transfer failed: %w", err)
		}

		if message.ID != MsgExtended || len(message.Payload) == 0 {
			continue
		}

		extendedID := message.Payload[0]

		if extendedID != LocalMetadataID && extendedID != utMetadataID {
			continue
		}

		header, consumed, err := bencode.DecodePrefix(message.Payload[1:])

		if err != nil {
			return nil, fmt.Errorf("peer: invalid metadata message: %w", err)
		}

		if header.Kind != bencode.KindDictionary {
			return nil, errors.New("peer: metadata message header is not a dictionary")
		}

		messageTypeValue := header.Get("msg_type")

		if messageTypeValue == nil || messageTypeValue.Kind != bencode.KindInteger {
			return nil, errors.New("peer: metadata message has no msg_type")
		}

		switch messageTypeValue.Int {

		case 0:
			// The peer is asking us for metadata. Leech-only mode never uploads it.
			continue

		case 1:

			pieceValue := header.Get("piece")

			if pieceValue == nil || pieceValue.Kind != bencode.KindInteger {
				return nil, errors.New("peer: metadata data message has no piece index")
			}

			pieceIndex := int(pieceValue.Int)

			if pieceIndex < 0 || pieceIndex >= pieceCount {
				return nil, fmt.Errorf("peer: metadata piece index %d out of range", pieceIndex)
			}

			if totalValue := header.Get("total_size"); totalValue != nil && totalValue.Kind == bencode.KindInteger && totalValue.Int != metadataSize {
				return nil, errors.New("peer: metadata total size mismatch")
			}

			data := message.Payload[1+consumed:]
			expectedLength := MetadataPieceSize

			if pieceIndex == pieceCount-1 {
				expectedLength = int(metadataSize) - pieceIndex*MetadataPieceSize
			}

			if len(data) != expectedLength {
				return nil, fmt.Errorf("peer: metadata piece %d has length %d, expected %d", pieceIndex, len(data), expectedLength)
			}

			if !received[pieceIndex] {

				copy(metadata[pieceIndex*MetadataPieceSize:], data)
				received[pieceIndex] = true
				receivedCount++
				outstanding--

				if progress != nil {
					progress(receivedCount, pieceCount)
				}

			}

			for nextRequest < pieceCount && outstanding < window {

				if err := requestPiece(nextRequest); err != nil {
					return nil, fmt.Errorf("peer: cannot request metadata piece %d: %w", nextRequest, err)
				}

				nextRequest++
				outstanding++

			}

		case 2:

			pieceIndex := -1

			if pieceValue := header.Get("piece"); pieceValue != nil && pieceValue.Kind == bencode.KindInteger {
				pieceIndex = int(pieceValue.Int)
			}

			return nil, fmt.Errorf("peer: metadata piece %d rejected", pieceIndex)

		default:
			return nil, fmt.Errorf("peer: unknown metadata message type %d", messageTypeValue.Int)

		}

	}

	if sha1.Sum(metadata) != infoHash {
		return nil, errors.New("peer: metadata hash mismatch")
	}

	return metadata, nil

}

func FetchMetadataFromAddr(ctx context.Context, address string, infoHash [20]byte, peerID [20]byte, timeout time.Duration, maxSize int64, progress MetadataProgress) ([]byte, error) {

	if timeout <= 0 {
		timeout = 30 * time.Second
	}

	dialer := net.Dialer{Timeout: timeout}

	connection, err := dialer.DialContext(ctx, "tcp", address)

	if err != nil {
		return nil, fmt.Errorf("peer: cannot connect to %s: %w", address, err)
	}

	return FetchMetadata(ctx, connection, infoHash, peerID, maxSize, progress)

}

func setConnectionDeadline(connection net.Conn, ctx context.Context, timeout time.Duration) {

	deadline := time.Now().Add(timeout)

	if contextDeadline, ok := ctx.Deadline(); ok && contextDeadline.Before(deadline) {
		deadline = contextDeadline
	}

	connection.SetDeadline(deadline)

}
