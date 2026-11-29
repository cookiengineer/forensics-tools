package trackers

import "context"
import "net"
import "net/http"
import "net/http/httptest"
import "testing"
import "time"
import "torrent/parsers/bencode"
import "torrent/structs"

func TestEscapeBytes(t *testing.T) {

	input := []byte{0x00, 0x20, '&', '+', '/', ':', 'A', 'z', '0', '-', '_', '.', '~'}

	expected := "%00%20%26%2B%2F%3AAz0-_.~"

	if result := EscapeBytes(input); result != expected {
		t.Fatalf("unexpected escape result: %q", result)
	}

}

func TestAnnounceHTTP(t *testing.T) {

	var infoHash [20]byte
	var peerID [20]byte

	for index := 0; index < 20; index++ {
		infoHash[index] = byte(index)
		peerID[index] = byte(0xf0 + index)
	}

	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {

		query := request.URL.Query()

		if query.Get("info_hash") != string(infoHash[:]) {
			t.Errorf("info_hash mismatch: %q", query.Get("info_hash"))
		}

		if query.Get("peer_id") != string(peerID[:]) {
			t.Errorf("peer_id mismatch: %q", query.Get("peer_id"))
		}

		if query.Get("port") != "6881" {
			t.Errorf("unexpected port: %q", query.Get("port"))
		}

		if query.Get("compact") != "1" {
			t.Errorf("unexpected compact: %q", query.Get("compact"))
		}

		response := bencode.NewDict()
		response.Set("interval", bencode.NewInteger(1800))
		response.Set("complete", bencode.NewInteger(5))
		response.Set("incomplete", bencode.NewInteger(7))
		response.Set("peers", bencode.NewBytes([]byte{127, 0, 0, 1, 0x1a, 0xe1}))

		data, err := response.Encode()

		if err != nil {
			t.Errorf("cannot encode response: %v", err)
			return
		}

		writer.Header().Set("Content-Type", "text/plain")
		writer.Write(data)

	}))

	defer server.Close()

	request := AnnounceRequest{
		InfoHash:   infoHash,
		PeerID:     peerID,
		Port:       6881,
		Uploaded:   0,
		Downloaded: 123,
		Left:       456,
		Event:      "started",
		NumWant:    200,
	}

	result, err := Announce(context.Background(), server.URL, request, 5*time.Second)

	if err != nil {
		t.Fatal(err)
	}

	if result.Interval != 1800*time.Second || result.Complete != 5 || result.Incomplete != 7 {
		t.Fatalf("unexpected result: %#v", result)
	}

	if len(result.Peers) != 1 || result.Peers[0].Addr() != "127.0.0.1:6881" {
		t.Fatalf("unexpected peers: %#v", result.Peers)
	}

}

func TestAnnounceHTTPFailureReason(t *testing.T) {

	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {

		response := bencode.NewDict()
		response.Set("failure reason", bencode.NewString("tracker is closed"))

		data, _ := response.Encode()
		writer.Write(data)

	}))

	defer server.Close()

	request := AnnounceRequest{Port: 6881}

	if _, err := Announce(context.Background(), server.URL, request, 5*time.Second); err == nil {
		t.Fatal("expected tracker failure reason error")
	}

}

func TestAnnounceHTTPNonCompactPeers(t *testing.T) {

	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {

		peer := bencode.NewDict()
		peer.Set("ip", bencode.NewString("192.0.2.10"))
		peer.Set("port", bencode.NewInteger(51413))

		response := bencode.NewDict()
		response.Set("peers", bencode.NewList(peer))

		data, _ := response.Encode()
		writer.Write(data)

	}))

	defer server.Close()

	result, err := Announce(context.Background(), server.URL, AnnounceRequest{Port: 6881}, 5*time.Second)

	if err != nil {
		t.Fatal(err)
	}

	if len(result.Peers) != 1 || result.Peers[0].Addr() != "192.0.2.10:51413" {
		t.Fatalf("unexpected peers: %#v", result.Peers)
	}

}

func TestMergePeersDeduplicates(t *testing.T) {

	results := []TrackerResult{
		{Result: &AnnounceResult{Peers: []structs.Peer{
			{IP: net.IPv4(127, 0, 0, 1), Port: 6881},
			{IP: net.IPv4(127, 0, 0, 2), Port: 6882},
		}}},
		{Result: &AnnounceResult{Peers: []structs.Peer{
			{IP: net.IPv4(127, 0, 0, 1), Port: 6881},
		}}},
	}

	peers := MergePeers(results)

	if len(peers) != 2 {
		t.Fatalf("unexpected peer count: %d", len(peers))
	}

}
