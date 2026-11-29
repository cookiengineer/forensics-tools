package peer

import "encoding/binary"
import "errors"
import "fmt"
import "io"

const (
	MsgChoke         byte = 0
	MsgUnchoke       byte = 1
	MsgInterested    byte = 2
	MsgNotInterested byte = 3
	MsgHave          byte = 4
	MsgBitfield      byte = 5
	MsgRequest       byte = 6
	MsgPiece         byte = 7
	MsgCancel        byte = 8
	MsgPort          byte = 9
	MsgExtended      byte = 20
	MsgKeepAlive     byte = 255
)

const MaxMessageSize = 4 << 20

type Message struct {
	ID      byte
	Payload []byte
}

func ReadMessage(reader io.Reader) (*Message, error) {

	return ReadMessageWithLimit(reader, MaxMessageSize)

}

func ReadMessageWithLimit(reader io.Reader, limit uint32) (*Message, error) {

	var lengthBuffer [4]byte

	if _, err := io.ReadFull(reader, lengthBuffer[:]); err != nil {
		return nil, err
	}

	length := binary.BigEndian.Uint32(lengthBuffer[:])

	if length == 0 {
		return &Message{ID: MsgKeepAlive}, nil
	}

	if limit > 0 && length > limit {
		return nil, fmt.Errorf("peer: message length %d exceeds limit %d", length, limit)
	}

	payload := make([]byte, length)

	if _, err := io.ReadFull(reader, payload); err != nil {
		return nil, err
	}

	return &Message{ID: payload[0], Payload: payload[1:]}, nil

}

func WriteMessage(writer io.Writer, id byte, payload []byte) error {

	if len(payload)+1 > int(^uint32(0)>>1) {
		return errors.New("peer: message is too large")
	}

	buffer := make([]byte, 5+len(payload))

	binary.BigEndian.PutUint32(buffer[0:4], uint32(len(payload)+1))
	buffer[4] = id
	copy(buffer[5:], payload)

	_, err := writer.Write(buffer)

	return err

}

func WriteKeepAlive(writer io.Writer) error {

	_, err := writer.Write([]byte{0, 0, 0, 0})

	return err

}
