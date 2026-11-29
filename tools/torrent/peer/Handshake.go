package peer

import "errors"
import "fmt"
import "io"

const ProtocolString = "BitTorrent protocol"
const HandshakeLength = 68

type Handshake struct {
	Reserved [8]byte
	InfoHash [20]byte
	PeerID   [20]byte
}

func NewHandshake(infoHash [20]byte, peerID [20]byte) *Handshake {

	handshake := &Handshake{
		InfoHash: infoHash,
		PeerID:   peerID,
	}

	handshake.Reserved[5] |= 0x10

	return handshake

}

func (handshake *Handshake) SupportsExtensions() bool {

	return handshake.Reserved[5]&0x10 != 0

}

func (handshake *Handshake) Write(writer io.Writer) error {

	if handshake == nil {
		return errors.New("peer: nil handshake")
	}

	buffer := make([]byte, HandshakeLength)

	buffer[0] = byte(len(ProtocolString))
	copy(buffer[1:20], ProtocolString)
	copy(buffer[20:28], handshake.Reserved[:])
	copy(buffer[28:48], handshake.InfoHash[:])
	copy(buffer[48:68], handshake.PeerID[:])

	_, err := writer.Write(buffer)

	return err

}

func ReadHandshake(reader io.Reader) (*Handshake, error) {

	buffer := make([]byte, HandshakeLength)

	if _, err := io.ReadFull(reader, buffer); err != nil {
		return nil, fmt.Errorf("peer: cannot read handshake: %w", err)
	}

	if buffer[0] != byte(len(ProtocolString)) {
		return nil, fmt.Errorf("peer: invalid protocol length %d", buffer[0])
	}

	if string(buffer[1:20]) != ProtocolString {
		return nil, fmt.Errorf("peer: invalid protocol string %q", string(buffer[1:20]))
	}

	handshake := &Handshake{}

	copy(handshake.Reserved[:], buffer[20:28])
	copy(handshake.InfoHash[:], buffer[28:48])
	copy(handshake.PeerID[:], buffer[48:68])

	return handshake, nil

}
