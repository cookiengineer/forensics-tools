package downloader

import "context"
import "errors"
import "fmt"
import "io"
import "net/http"
import "net/url"
import "strings"
import "sync"
import "time"
import "torrent/structs"

type WebSeed struct {
	Torrent *structs.Torrent
	URLs    []string
	Client  *http.Client

	mutex    sync.Mutex
	failures map[string]int
	badUntil map[string]time.Time
}

func NewWebSeed(torrent *structs.Torrent, urls []string, timeout time.Duration) *WebSeed {

	if timeout <= 0 {
		timeout = 30 * time.Second
	}

	unique := make([]string, 0)

	for _, rawURL := range urls {

		rawURL = strings.TrimSpace(rawURL)

		if !strings.HasPrefix(rawURL, "http://") && !strings.HasPrefix(rawURL, "https://") {
			continue
		}

		found := false

		for _, existing := range unique {
			if existing == rawURL {
				found = true
				break
			}
		}

		if !found {
			unique = append(unique, rawURL)
		}

	}

	return &WebSeed{
		Torrent:  torrent,
		URLs:     unique,
		Client:   &http.Client{Timeout: timeout},
		failures: make(map[string]int),
		badUntil: make(map[string]time.Time),
	}

}

func (webSeed *WebSeed) HasURLs() bool {

	return len(webSeed.availableURLs()) > 0

}

func (webSeed *WebSeed) DownloadPiece(ctx context.Context, index int) ([]byte, error) {

	if webSeed.Torrent == nil {
		return nil, errors.New("downloader: web seed has no torrent")
	}

	length := int(webSeed.Torrent.PieceSize(index))

	if length <= 0 {
		return []byte{}, nil
	}

	urls := webSeed.availableURLs()

	if len(urls) == 0 {
		return nil, errors.New("downloader: no usable web seed URLs")
	}

	var lastError error

	for _, rawURL := range urls {

		data, err := webSeed.downloadFrom(ctx, rawURL, index)

		if err == nil {
			webSeed.recordSuccess(rawURL)
			return data, nil
		}

		webSeed.recordFailure(rawURL)
		lastError = err

	}

	if lastError == nil {
		lastError = errors.New("downloader: no web seed downloaded the piece")
	}

	return nil, lastError

}

func (webSeed *WebSeed) downloadFrom(ctx context.Context, rawURL string, index int) ([]byte, error) {

	length := int(webSeed.Torrent.PieceSize(index))

	if length <= 0 {
		return []byte{}, nil
	}

	buffer := make([]byte, length)
	globalOffset := int64(index) * webSeed.Torrent.Info.PieceLength
	globalEnd := globalOffset + int64(length)

	for fileIndex := 0; fileIndex < len(webSeed.Torrent.Info.Files); fileIndex++ {

		file := webSeed.Torrent.Info.Files[fileIndex]

		if file.Offset >= globalEnd {
			break
		}

		if file.Offset+file.Length <= globalOffset {
			continue
		}

		segmentStart := globalOffset

		if file.Offset > segmentStart {
			segmentStart = file.Offset
		}

		segmentEnd := globalEnd

		if file.Offset+file.Length < segmentEnd {
			segmentEnd = file.Offset + file.Length
		}

		if segmentEnd <= segmentStart {
			continue
		}

		bufferOffset := int(segmentStart - globalOffset)
		fileOffset := segmentStart - file.Offset
		segmentLength := segmentEnd - segmentStart

		if file.Padding {
			continue
		}

		var segmentError error

		for _, candidate := range webSeed.candidates(rawURL, file) {

			data, err := webSeed.fetchRange(ctx, candidate, fileOffset, segmentLength)

			if err == nil {
				copy(buffer[bufferOffset:bufferOffset+int(segmentLength)], data)
				segmentError = nil
				break
			}

			segmentError = err

		}

		if segmentError != nil {
			return nil, segmentError
		}

	}

	return buffer, nil

}

func (webSeed *WebSeed) candidates(rawURL string, file structs.TorrentFile) []string {

	joined, err := url.JoinPath(rawURL, file.Path...)

	if err != nil {
		joined = rawURL
	}

	result := make([]string, 0, 2)

	add := func(value string) {

		if value == "" {
			return
		}

		for _, existing := range result {
			if existing == value {
				return
			}
		}

		result = append(result, value)

	}

	if webSeed.Torrent.Info.SingleFile {
		add(rawURL)
		add(joined)
	} else {
		add(joined)
		add(rawURL)
	}

	return result

}

func (webSeed *WebSeed) fetchRange(ctx context.Context, rawURL string, start int64, length int64) ([]byte, error) {

	request, err := http.NewRequestWithContext(ctx, "GET", rawURL, nil)

	if err != nil {
		return nil, fmt.Errorf("downloader: invalid web seed URL: %w", err)
	}

	request.Header.Set("User-Agent", "torrent-dl/1.0")
	request.Header.Set("Range", fmt.Sprintf("bytes=%d-%d", start, start+length-1))

	response, err := webSeed.Client.Do(request)

	if err != nil {
		return nil, fmt.Errorf("downloader: web seed request failed: %w", err)
	}

	defer response.Body.Close()

	switch response.StatusCode {

	case http.StatusPartialContent:

		data := make([]byte, length)

		if _, err := io.ReadFull(response.Body, data); err != nil {
			return nil, fmt.Errorf("downloader: cannot read web seed range: %w", err)
		}

		return data, nil

	case http.StatusOK:

		if start == 0 && response.ContentLength == length {

			data := make([]byte, length)

			if _, err := io.ReadFull(response.Body, data); err != nil {
				return nil, fmt.Errorf("downloader: cannot read web seed body: %w", err)
			}

			return data, nil

		}

		return nil, errors.New("downloader: web seed ignored the Range request")

	default:

		body, _ := io.ReadAll(io.LimitReader(response.Body, 256))
		message := strings.TrimSpace(string(body))

		if message != "" {
			return nil, fmt.Errorf("downloader: web seed HTTP status %d: %s", response.StatusCode, message)
		}

		return nil, fmt.Errorf("downloader: web seed HTTP status %d", response.StatusCode)

	}

}

func (webSeed *WebSeed) availableURLs() []string {

	webSeed.mutex.Lock()
	defer webSeed.mutex.Unlock()

	now := time.Now()
	result := make([]string, 0, len(webSeed.URLs))

	for _, rawURL := range webSeed.URLs {

		if until, exists := webSeed.badUntil[rawURL]; exists && now.Before(until) {
			continue
		}

		result = append(result, rawURL)

	}

	return result

}

func (webSeed *WebSeed) recordFailure(rawURL string) {

	webSeed.mutex.Lock()
	defer webSeed.mutex.Unlock()

	webSeed.failures[rawURL]++

	if webSeed.failures[rawURL] >= 3 {
		webSeed.badUntil[rawURL] = time.Now().Add(30 * time.Second)
		webSeed.failures[rawURL] = 0
	}

}

func (webSeed *WebSeed) recordSuccess(rawURL string) {

	webSeed.mutex.Lock()
	defer webSeed.mutex.Unlock()

	webSeed.failures[rawURL] = 0
	delete(webSeed.badUntil, rawURL)

}
