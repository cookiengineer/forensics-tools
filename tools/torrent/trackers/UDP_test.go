package trackers

import "context"
import "encoding/binary"
import "fmt"
import "net"
import "testing"
import "time"

func TestAnnounceUDP(t *testing.T) {

	server, err := net.ListenUDP("udp", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 0})

	if err != nil {
		t.Fatal(err)
	}

	defer server.Close()

	serverError := make(chan error, 1)

	go func() {

		buffer := make([]byte, 2048)

		// Connect request
		count, remote, err := server.ReadFromUDP(buffer)

		if err != nil {
			serverError <- err
			return
		}

		if count != 16 {
			serverError <- fmt.Errorf("unexpected connect request length: %d", count)
			return
		}

		if binary.BigEndian.Uint64(buffer[0:8]) != udpProtocolID {
			serverError <- fmt.Errorf("unexpected protocol ID")
			return
		}

		connectTransaction := binary.BigEndian.Uint32(buffer[12:16])
		connectResponse := make([]byte, 16)
		binary.BigEndian.PutUint32(connectResponse[0:4], 0)
		binary.BigEndian.PutUint32(connectResponse[4:8], connectTransaction)
		binary.BigEndian.PutUint64(connectResponse[8:16], 0x1122334455667788)

		if _, err := server.WriteToUDP(connectResponse, remote); err != nil {
			serverError <- err
			return
		}

		// Announce request
		count, remote, err = server.ReadFromUDP(buffer)

		if err != nil {
			serverError <- err
			return
		}

		if count != 98 {
			serverError <- fmt.Errorf("unexpected announce request length: %d", count)
			return
		}

		if binary.BigEndian.Uint32(buffer[8:12]) != 1 {
			serverError <- fmt.Errorf("unexpected announce action")
			return
		}

		announceTransaction := binary.BigEndian.Uint32(buffer[12:16])
		announceResponse := make([]byte, 20+6)
		binary.BigEndian.PutUint32(announceResponse[0:4], 1)
		binary.BigEndian.PutUint32(announceResponse[4:8], announceTransaction)
		binary.BigEndian.PutUint32(announceResponse[8:12], 900)
		binary.BigEndian.PutUint32(announceResponse[12:16], 2)
		binary.BigEndian.PutUint32(announceResponse[16:20], 3)
		copy(announceResponse[20:], []byte{127, 0, 0, 1, 0x1a, 0xe1})

		if _, err := server.WriteToUDP(announceResponse, remote); err != nil {
			serverError <- err
			return
		}

		serverError <- nil

	}()

	address := server.LocalAddr().String()

	result, err := Announce(context.Background(), "udp://"+address+"/announce", AnnounceRequest{
		Port:    6881,
		Event:   "started",
		NumWant: 200,
	}, 2*time.Second)

	if err != nil {
		t.Fatal(err)
	}

	if err := <-serverError; err != nil {
		t.Fatal(err)
	}

	if result.Interval != 900*time.Second || result.Complete != 3 || result.Incomplete != 2 {
		t.Fatalf("unexpected result: %#v", result)
	}

	if len(result.Peers) != 1 || result.Peers[0].Addr() != "127.0.0.1:6881" {
		t.Fatalf("unexpected peers: %#v", result.Peers)
	}

}

func TestAnnounceUDPError(t *testing.T) {

	server, err := net.ListenUDP("udp", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 0})

	if err != nil {
		t.Fatal(err)
	}

	defer server.Close()

	go func() {

		buffer := make([]byte, 2048)
		_, remote, err := server.ReadFromUDP(buffer)

		if err != nil {
			return
		}

		transaction := binary.BigEndian.Uint32(buffer[12:16])
		response := make([]byte, 8+len("tracker is closed"))
		binary.BigEndian.PutUint32(response[0:4], 3)
		binary.BigEndian.PutUint32(response[4:8], transaction)
		copy(response[8:], []byte("tracker is closed"))
		server.WriteToUDP(response, remote)

	}()

	address := server.LocalAddr().String()

	if _, err := Announce(context.Background(), "udp://"+address+"/announce", AnnounceRequest{Port: 6881}, 2*time.Second); err == nil {
		t.Fatal("expected UDP tracker error")
	}

}
