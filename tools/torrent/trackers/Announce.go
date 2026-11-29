package trackers

import "context"
import "fmt"
import "net/url"
import "sort"
import "strings"
import "sync"
import "time"
import "torrent/structs"

type AnnounceRequest struct {
	InfoHash   [20]byte
	PeerID     [20]byte
	Port       uint16
	Uploaded   int64
	Downloaded int64
	Left       int64
	Event      string
	NumWant    int
}

type AnnounceResult struct {
	Peers      []structs.Peer
	Interval   time.Duration
	Complete   int
	Incomplete int
}

type TrackerResult struct {
	Tracker string
	Result  *AnnounceResult
	Err     error
}

func Announce(ctx context.Context, tracker string, request AnnounceRequest, timeout time.Duration) (*AnnounceResult, error) {

	parsed, err := url.Parse(strings.TrimSpace(tracker))

	if err != nil {
		return nil, fmt.Errorf("tracker: invalid URL: %w", err)
	}

	if timeout <= 0 {
		timeout = 10 * time.Second
	}

	switch strings.ToLower(parsed.Scheme) {

	case "http", "https":
		return announceHTTP(ctx, parsed, request, timeout)

	case "udp":
		return announceUDP(ctx, parsed, request, timeout)

	default:
		return nil, fmt.Errorf("tracker: unsupported scheme %q", parsed.Scheme)

	}

}

func AnnounceAll(ctx context.Context, urls []string, request AnnounceRequest, timeout time.Duration, concurrency int) []TrackerResult {

	if concurrency <= 0 {
		concurrency = 32
	}

	unique := make([]string, 0)

	for _, tracker := range urls {

		tracker = strings.TrimSpace(tracker)

		if tracker == "" {
			continue
		}

		found := false

		for _, existing := range unique {
			if existing == tracker {
				found = true
				break
			}
		}

		if !found {
			unique = append(unique, tracker)
		}

	}

	results := make([]TrackerResult, 0, len(unique))
	var mutex sync.Mutex
	var waitGroup sync.WaitGroup

	semaphore := make(chan struct{}, concurrency)

	for _, tracker := range unique {

		waitGroup.Add(1)

		go func(tracker string) {

			defer waitGroup.Done()

			select {
			case semaphore <- struct{}{}:
			case <-ctx.Done():
				mutex.Lock()
				results = append(results, TrackerResult{Tracker: tracker, Err: ctx.Err()})
				mutex.Unlock()
				return
			}

			defer func() { <-semaphore }()

			result, err := Announce(ctx, tracker, request, timeout)

			mutex.Lock()
			results = append(results, TrackerResult{Tracker: tracker, Result: result, Err: err})
			mutex.Unlock()

		}(tracker)

	}

	waitGroup.Wait()

	sort.Slice(results, func(a int, b int) bool {
		return results[a].Tracker < results[b].Tracker
	})

	return results

}

func MergePeers(results []TrackerResult) []structs.Peer {

	seen := make(map[string]bool)
	peers := make([]structs.Peer, 0)

	for _, result := range results {

		if result.Result == nil {
			continue
		}

		for _, peer := range result.Result.Peers {

			address := peer.Addr()

			if address == "" || seen[address] {
				continue
			}

			seen[address] = true
			peers = append(peers, peer)

		}

	}

	return peers

}

func EscapeBytes(value []byte) string {

	const hexDigits = "0123456789ABCDEF"

	var result strings.Builder

	for _, character := range value {

		if (character >= 'a' && character <= 'z') ||
			(character >= 'A' && character <= 'Z') ||
			(character >= '0' && character <= '9') ||
			character == '-' || character == '_' || character == '.' || character == '~' {
			result.WriteByte(character)
		} else {
			result.WriteByte('%')
			result.WriteByte(hexDigits[character>>4])
			result.WriteByte(hexDigits[character&0x0f])
		}

	}

	return result.String()

}

func eventCode(event string) (uint32, error) {

	switch strings.ToLower(strings.TrimSpace(event)) {

	case "":
		return 0, nil
	case "completed":
		return 1, nil
	case "started":
		return 2, nil
	case "stopped":
		return 3, nil
	default:
		return 0, fmt.Errorf("tracker: unsupported event %q", event)

	}

}
