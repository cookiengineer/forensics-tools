package peer

import "bytes"
import "testing"

func TestHandshakeRoundTrip(t *testing.T) {

	var infoHash [20]byte
	var peerID [20]byte

	for index := 0; index < 20; index++ {
		infoHash[index] = byte(index)
		peerID[index] = byte(0x80 + index)
	}

	handshake := NewHandshake(infoHash, peerID)

	if !handshake.SupportsExtensions() {
		t.Fatal("new handshake should advertise extension support")
	}

	var buffer bytes.Buffer

	if err := handshake.Write(&buffer); err != nil {
		t.Fatal(err)
	}

	if buffer.Len() != HandshakeLength {
		t.Fatalf("unexpected handshake length: %d", buffer.Len())
	}

	decoded, err := ReadHandshake(&buffer)

	if err != nil {
		t.Fatal(err)
	}

	if decoded.InfoHash != infoHash || decoded.PeerID != peerID {
		t.Fatalf("handshake values changed")
	}

}

func TestReadHandshakeRejectsInvalidProtocol(t *testing.T) {

	buffer := make([]byte, HandshakeLength)
	buffer[0] = 19
	copy(buffer[1:20], "Wrong protocol str!")

	if _, err := ReadHandshake(bytes.NewReader(buffer)); err == nil {
		t.Fatal("expected invalid protocol error")
	}

}
