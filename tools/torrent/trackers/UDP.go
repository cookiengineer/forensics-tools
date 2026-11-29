package trackers

import "context"
import "crypto/rand"
import "encoding/binary"
import "errors"
import "fmt"
import "net"
import "net/url"
import "time"
import "torrent/structs"

const udpProtocolID uint64 = 0x41727101980

func announceUDP(ctx context.Context, tracker *url.URL, request AnnounceRequest, timeout time.Duration) (*AnnounceResult, error) {

	if ctx == nil {
		ctx = context.Background()
	}

	if tracker.Host == "" {
		return nil, errors.New("tracker: UDP URL has no host")
	}

	dialer := net.Dialer{Timeout: timeout}

	connection, err := dialer.DialContext(ctx, "udp", tracker.Host)

	if err != nil {
		return nil, fmt.Errorf("tracker: cannot connect to UDP tracker: %w", err)
	}

	defer connection.Close()

	deadline := time.Now().Add(timeout)

	if contextDeadline, ok := ctx.Deadline(); ok && contextDeadline.Before(deadline) {
		deadline = contextDeadline
	}

	connection.SetDeadline(deadline)

	done := make(chan struct{})

	go func() {

		select {
		case <-ctx.Done():
			connection.Close()
		case <-done:
		}

	}()

	defer close(done)

	connectTransaction, err := randomTransactionID()

	if err != nil {
		return nil, err
	}

	connectPacket := make([]byte, 16)
	binary.BigEndian.PutUint64(connectPacket[0:8], udpProtocolID)
	binary.BigEndian.PutUint32(connectPacket[8:12], 0)
	binary.BigEndian.PutUint32(connectPacket[12:16], connectTransaction)

	if _, err := connection.Write(connectPacket); err != nil {
		return nil, fmt.Errorf("tracker: cannot send UDP connect: %w", err)
	}

	response := make([]byte, 4096)

	count, err := connection.Read(response)

	if err != nil {
		return nil, fmt.Errorf("tracker: cannot read UDP connect response: %w", err)
	}

	if count < 16 {
		return nil, errors.New("tracker: UDP connect response is too short")
	}

	action := binary.BigEndian.Uint32(response[0:4])
	transaction := binary.BigEndian.Uint32(response[4:8])

	if action == 3 {
		return nil, fmt.Errorf("tracker: %s", stringsFromBytes(response[8:count]))
	}

	if action != 0 {
		return nil, fmt.Errorf("tracker: unexpected UDP action %d", action)
	}

	if transaction != connectTransaction {
		return nil, errors.New("tracker: UDP transaction ID mismatch")
	}

	connectionID := binary.BigEndian.Uint64(response[8:16])

	announceTransaction, err := randomTransactionID()

	if err != nil {
		return nil, err
	}

	announcePacket := make([]byte, 98)

	binary.BigEndian.PutUint64(announcePacket[0:8], connectionID)
	binary.BigEndian.PutUint32(announcePacket[8:12], 1)
	binary.BigEndian.PutUint32(announcePacket[12:16], announceTransaction)

	copy(announcePacket[16:36], request.InfoHash[:])
	copy(announcePacket[36:56], request.PeerID[:])

	binary.BigEndian.PutUint64(announcePacket[56:64], uint64(request.Downloaded))
	binary.BigEndian.PutUint64(announcePacket[64:72], uint64(request.Left))
	binary.BigEndian.PutUint64(announcePacket[72:80], uint64(request.Uploaded))

	code, err := eventCode(request.Event)

	if err != nil {
		return nil, err
	}

	binary.BigEndian.PutUint32(announcePacket[80:84], code)
	binary.BigEndian.PutUint32(announcePacket[84:88], 0)

	key, err := randomTransactionID()

	if err != nil {
		return nil, err
	}

	binary.BigEndian.PutUint32(announcePacket[88:92], key)
	binary.BigEndian.PutUint32(announcePacket[92:96], uint32(int32(requestNumWant(request.NumWant))))
	binary.BigEndian.PutUint16(announcePacket[96:98], request.Port)

	if _, err := connection.Write(announcePacket); err != nil {
		return nil, fmt.Errorf("tracker: cannot send UDP announce: %w", err)
	}

	count, err = connection.Read(response)

	if err != nil {
		return nil, fmt.Errorf("tracker: cannot read UDP announce response: %w", err)
	}

	if count < 20 {
		return nil, errors.New("tracker: UDP announce response is too short")
	}

	action = binary.BigEndian.Uint32(response[0:4])
	transaction = binary.BigEndian.Uint32(response[4:8])

	if action == 3 {
		return nil, fmt.Errorf("tracker: %s", stringsFromBytes(response[8:count]))
	}

	if action != 1 {
		return nil, fmt.Errorf("tracker: unexpected UDP action %d", action)
	}

	if transaction != announceTransaction {
		return nil, errors.New("tracker: UDP transaction ID mismatch")
	}

	result := &AnnounceResult{
		Interval:   time.Duration(binary.BigEndian.Uint32(response[8:12])) * time.Second,
		Incomplete: int(binary.BigEndian.Uint32(response[12:16])),
		Complete:   int(binary.BigEndian.Uint32(response[16:20])),
	}

	peerBytes := response[20:count]

	if len(peerBytes)%6 != 0 {
		return nil, errors.New("tracker: UDP peer list length is not divisible by 6")
	}

	for index := 0; index < len(peerBytes); index += 6 {

		ip := net.IPv4(peerBytes[index], peerBytes[index+1], peerBytes[index+2], peerBytes[index+3])
		port := binary.BigEndian.Uint16(peerBytes[index+4 : index+6])

		if port == 0 {
			continue
		}

		result.Peers = append(result.Peers, structs.Peer{IP: ip, Port: port})

	}

	return result, nil

}

func randomTransactionID() (uint32, error) {

	var bytes [4]byte

	if _, err := rand.Read(bytes[:]); err != nil {
		return 0, fmt.Errorf("tracker: cannot generate transaction ID: %w", err)
	}

	return binary.BigEndian.Uint32(bytes[:]), nil

}

func stringsFromBytes(value []byte) string {

	result := make([]byte, len(value))

	copy(result, value)

	return string(result)

}
