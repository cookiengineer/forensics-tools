package trackers

import "context"
import "encoding/binary"
import "errors"
import "fmt"
import "io"
import "net"
import "net/http"
import "net/url"
import "strconv"
import "strings"
import "time"
import "torrent/parsers/bencode"
import "torrent/structs"

func announceHTTP(ctx context.Context, tracker *url.URL, request AnnounceRequest, timeout time.Duration) (*AnnounceResult, error) {

	query := tracker.RawQuery

	parameters := []string{
		"info_hash=" + EscapeBytes(request.InfoHash[:]),
		"peer_id=" + EscapeBytes(request.PeerID[:]),
		"port=" + strconv.Itoa(int(request.Port)),
		"uploaded=" + strconv.FormatInt(request.Uploaded, 10),
		"downloaded=" + strconv.FormatInt(request.Downloaded, 10),
		"left=" + strconv.FormatInt(request.Left, 10),
		"compact=1",
		"numwant=" + strconv.Itoa(requestNumWant(request.NumWant)),
	}

	if request.Event != "" {
		parameters = append(parameters, "event="+url.QueryEscape(request.Event))
	}

	if query != "" {
		query += "&"
	}

	tracker.RawQuery = query + strings.Join(parameters, "&")

	httpRequest, err := http.NewRequestWithContext(ctx, "GET", tracker.String(), nil)

	if err != nil {
		return nil, fmt.Errorf("tracker: cannot create HTTP request: %w", err)
	}

	httpRequest.Header.Set("User-Agent", "torrent-dl/1.0")
	httpRequest.Header.Set("Accept", "text/plain, application/octet-stream, */*")

	client := &http.Client{Timeout: timeout}

	response, err := client.Do(httpRequest)

	if err != nil {
		return nil, fmt.Errorf("tracker: HTTP request failed: %w", err)
	}

	defer response.Body.Close()

	if response.StatusCode != http.StatusOK {

		body, _ := io.ReadAll(io.LimitReader(response.Body, 512))
		message := strings.TrimSpace(string(body))

		if message != "" {
			return nil, fmt.Errorf("tracker: HTTP status %d: %s", response.StatusCode, message)
		}

		return nil, fmt.Errorf("tracker: HTTP status %d", response.StatusCode)

	}

	data, err := io.ReadAll(io.LimitReader(response.Body, 4<<20))

	if err != nil {
		return nil, fmt.Errorf("tracker: cannot read response: %w", err)
	}

	value, err := bencode.Decode(data)

	if err != nil {
		return nil, fmt.Errorf("tracker: invalid response: %w", err)
	}

	if value.Kind != bencode.KindDictionary {
		return nil, errors.New("tracker: response is not a dictionary")
	}

	if failure := value.Get("failure reason"); failure != nil && failure.Kind == bencode.KindString {
		return nil, fmt.Errorf("tracker: %s", string(failure.Bytes))
	}

	result := &AnnounceResult{}

	if interval := value.Get("interval"); interval != nil && interval.Kind == bencode.KindInteger {

		if interval.Int > 0 {
			result.Interval = time.Duration(interval.Int) * time.Second
		}

	}

	if complete := value.Get("complete"); complete != nil && complete.Kind == bencode.KindInteger {
		result.Complete = int(complete.Int)
	}

	if incomplete := value.Get("incomplete"); incomplete != nil && incomplete.Kind == bencode.KindInteger {
		result.Incomplete = int(incomplete.Int)
	}

	peers, err := parseHTTPPeers(value.Get("peers"))

	if err != nil {
		return nil, err
	}

	result.Peers = append(result.Peers, peers...)

	peers6, err := parseHTTPPeers6(value.Get("peers6"))

	if err != nil {
		return nil, err
	}

	result.Peers = append(result.Peers, peers6...)

	return result, nil

}

func parseHTTPPeers(value *bencode.Value) ([]structs.Peer, error) {

	if value == nil {
		return nil, nil
	}

	switch value.Kind {

	case bencode.KindString:

		if len(value.Bytes)%6 != 0 {
			return nil, errors.New("tracker: compact peers length is not divisible by 6")
		}

		peers := make([]structs.Peer, 0, len(value.Bytes)/6)

		for index := 0; index < len(value.Bytes); index += 6 {

			ip := net.IPv4(value.Bytes[index], value.Bytes[index+1], value.Bytes[index+2], value.Bytes[index+3])
			port := binary.BigEndian.Uint16(value.Bytes[index+4 : index+6])

			if port == 0 {
				continue
			}

			peers = append(peers, structs.Peer{IP: ip, Port: port})

		}

		return peers, nil

	case bencode.KindList:

		peers := make([]structs.Peer, 0, len(value.List))

		for _, entry := range value.List {

			if entry == nil || entry.Kind != bencode.KindDictionary {
				continue
			}

			ipValue := entry.Get("ip")

			if ipValue == nil || ipValue.Kind != bencode.KindString {
				continue
			}

			portValue := entry.Get("port")

			if portValue == nil || portValue.Kind != bencode.KindInteger {
				continue
			}

			ip := net.ParseIP(string(ipValue.Bytes))

			if ip == nil || portValue.Int <= 0 || portValue.Int > 65535 {
				continue
			}

			peers = append(peers, structs.Peer{IP: ip, Port: uint16(portValue.Int)})

		}

		return peers, nil

	default:
		return nil, errors.New("tracker: peers value has an unknown type")

	}

}

func parseHTTPPeers6(value *bencode.Value) ([]structs.Peer, error) {

	if value == nil {
		return nil, nil
	}

	if value.Kind != bencode.KindString {
		return nil, errors.New("tracker: peers6 value is not a string")
	}

	if len(value.Bytes)%18 != 0 {
		return nil, errors.New("tracker: compact peers6 length is not divisible by 18")
	}

	peers := make([]structs.Peer, 0, len(value.Bytes)/18)

	for index := 0; index < len(value.Bytes); index += 18 {

		ip := make(net.IP, net.IPv6len)
		copy(ip, value.Bytes[index:index+16])
		port := binary.BigEndian.Uint16(value.Bytes[index+16 : index+18])

		if port == 0 {
			continue
		}

		peers = append(peers, structs.Peer{IP: ip, Port: port})

	}

	return peers, nil

}

func requestNumWant(value int) int {

	if value <= 0 {
		return 200
	}

	return value

}
