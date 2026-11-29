package peer

import "bytes"
import "encoding/binary"
import "testing"

func TestMessageRoundTrip(t *testing.T) {

	payload := []byte{0x01, 0x02, 0x03, 0x04}

	var buffer bytes.Buffer

	if err := WriteMessage(&buffer, MsgRequest, payload); err != nil {
		t.Fatal(err)
	}

	message, err := ReadMessage(&buffer)

	if err != nil {
		t.Fatal(err)
	}

	if message.ID != MsgRequest {
		t.Fatalf("unexpected message ID: %d", message.ID)
	}

	if !bytes.Equal(message.Payload, payload) {
		t.Fatalf("unexpected payload: %v", message.Payload)
	}

}

func TestKeepAlive(t *testing.T) {

	var buffer bytes.Buffer

	if err := WriteKeepAlive(&buffer); err != nil {
		t.Fatal(err)
	}

	message, err := ReadMessage(&buffer)

	if err != nil {
		t.Fatal(err)
	}

	if message.ID != MsgKeepAlive {
		t.Fatalf("unexpected keep-alive ID: %d", message.ID)
	}

}

func TestReadMessageLimit(t *testing.T) {

	buffer := make([]byte, 4+100)

	binary.BigEndian.PutUint32(buffer[0:4], 100)

	if _, err := ReadMessageWithLimit(bytes.NewReader(buffer), 10); err == nil {
		t.Fatal("expected message size limit error")
	}

}

func TestWriteAndReadMessagePayload(t *testing.T) {

	var buffer bytes.Buffer

	payload := make([]byte, 32)

	if err := WriteMessage(&buffer, MsgPiece, payload); err != nil {
		t.Fatal(err)
	}

	message, err := ReadMessage(&buffer)

	if err != nil {
		t.Fatal(err)
	}

	if message.ID != MsgPiece || len(message.Payload) != 32 {
		t.Fatalf("unexpected message: %#v", message)
	}

}
