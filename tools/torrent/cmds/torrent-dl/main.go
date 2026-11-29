package main

import "context"
import "crypto/rand"
import "encoding/hex"
import "errors"
import "flag"
import "fmt"
import "io"
import "net/http"
import "net/url"
import "os"
import "os/signal"
import "path/filepath"
import "strings"
import "sync"
import "time"
import "torrent/downloader"
import "torrent/peer"
import "torrent/progress"
import "torrent/structs"
import "torrent/trackers"

type options struct {
	Directory         string
	Force             bool
	NoDefaultTrackers bool
	NoWebSeeds        bool
	MaxPeers          int
	Timeout           time.Duration
	Port              int
	Verbose           bool
}

func main() {

	showUsage := func() {

		fmt.Println("Usage: torrent-dl <magnet:url>")
		fmt.Println("Usage: torrent-dl <http(s)://torrent-url>")
		fmt.Println("Usage: torrent-dl <file.torrent>")
		fmt.Println("")
		fmt.Println("Options:")
		fmt.Println("")
		fmt.Println("    --dir <path>             output directory (default: current directory)")
		fmt.Println("    --force                  replace mismatched existing files")
		fmt.Println("    --no-default-trackers    do not merge the embedded default tracker list")
		fmt.Println("    --no-web-seeds           disable HTTP web-seed downloads")
		fmt.Println("    --max-peers <n>          maximum concurrent peer connections (default: 50)")
		fmt.Println("    --timeout <duration>     network timeout (default: 30s)")
		fmt.Println("    --port <n>               port reported to trackers (default: 6881)")
		fmt.Println("    --verbose                print tracker and peer details")
		fmt.Println("")
		fmt.Println("Examples:")
		fmt.Println("")
		fmt.Println("    # download a magnet link")
		fmt.Println("    torrent-dl \"magnet:?xt=urn:btih:a55ac5f0580c53777cfa765d1f86e50dcac50fc0\"")
		fmt.Println("")
		fmt.Println("    # download the .torrent file from an HTTP(S) URL first")
		fmt.Println("    torrent-dl https://example.com/path/to/example.torrent")
		fmt.Println("")
		fmt.Println("    # download using an existing .torrent file")
		fmt.Println("    torrent-dl ./example.torrent")
		fmt.Println("")

	}

	flag.Usage = showUsage

	directory := flag.String("dir", ".", "output directory")
	force := flag.Bool("force", false, "replace mismatched existing files")
	noDefaultTrackers := flag.Bool("no-default-trackers", false, "do not merge default trackers")
	noWebSeeds := flag.Bool("no-web-seeds", false, "disable web seeds")
	maxPeers := flag.Int("max-peers", 50, "maximum peer connections")
	timeout := flag.Duration("timeout", 30*time.Second, "network timeout")
	port := flag.Int("port", 6881, "tracker port")
	verbose := flag.Bool("verbose", false, "verbose output")

	flag.Parse()

	if flag.NArg() != 1 {

		showUsage()
		os.Exit(1)

	}

	if *port <= 0 || *port > 65535 {
		fmt.Fprintln(os.Stderr, "ERROR: --port must be between 1 and 65535")
		os.Exit(1)
	}

	settings := options{
		Directory:         *directory,
		Force:             *force,
		NoDefaultTrackers: *noDefaultTrackers,
		NoWebSeeds:        *noWebSeeds,
		MaxPeers:          *maxPeers,
		Timeout:           *timeout,
		Port:              *port,
		Verbose:           *verbose,
	}

	if settings.Timeout <= 0 {
		settings.Timeout = 30 * time.Second
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()

	if err := run(ctx, flag.Arg(0), settings); err != nil {
		fmt.Fprintln(os.Stderr, "ERROR: "+err.Error())
		os.Exit(1)
	}

}

func run(ctx context.Context, argument string, settings options) error {

	argument = strings.TrimSpace(argument)

	if settings.Directory == "" {
		settings.Directory = "."
	}

	if err := os.MkdirAll(settings.Directory, 0755); err != nil {
		return fmt.Errorf("cannot create output directory: %w", err)
	}

	peerID := newPeerID()
	startedAt := time.Now()

	var torrent *structs.Torrent
	var trackerURLs []string
	var webSeeds []string

	if strings.HasPrefix(argument, "magnet:?") {

		magnet := structs.NewMagnet(argument)

		if magnet.ExactTopic == "" {
			return errors.New("invalid magnet link: missing urn:btih exact topic")
		}

		infoHash, err := magnet.InfoHash()

		if err != nil {
			return err
		}

		originalTrackers := len(magnet.Trackers)

		if !settings.NoDefaultTrackers {

			for _, tracker := range trackers.Trackers {
				magnet.AddTracker(tracker)
			}

		}

		fmt.Printf("> Info hash: %s\n", hex.EncodeToString(infoHash[:]))
		fmt.Printf("> Trackers: %d original, %d patched\n", originalTrackers, len(magnet.Trackers))

		if settings.Verbose {
			fmt.Fprintf(os.Stderr, "> Patched magnet: %s\n", magnet.Render())
		}

		if existingPath, existingTorrent, err := findMatchingTorrent(settings.Directory, infoHash); err == nil && existingTorrent != nil {

			fmt.Printf("> Using existing torrent file: %s\n", existingPath)

			torrent = existingTorrent
			trackerURLs = mergeStrings(existingTorrent.Trackers(), magnet.Trackers)
			webSeeds = mergeStrings(existingTorrent.URLList, magnet.WebSeeds)

		} else {

			metadata, err := fetchMagnetMetadata(ctx, infoHash, magnet.Trackers, peerID, settings)

			if err != nil {
				return err
			}

			torrentData, err := structs.BuildTorrentFile(metadata, magnet.Trackers, magnet.WebSeeds)

			if err != nil {
				return err
			}

			torrent, err = structs.ParseTorrent(torrentData)

			if err != nil {
				return fmt.Errorf("cannot parse downloaded metadata: %w", err)
			}

			if torrent.InfoHash != infoHash {
				return errors.New("downloaded metadata has an unexpected info hash")
			}

			torrentPath, err := writeTorrentFile(settings.Directory, torrent, torrentData, settings.Force)

			if err != nil {
				return err
			}

			fmt.Printf("> Saved torrent file: %s\n", torrentPath)

			trackerURLs = mergeStrings(torrent.Trackers(), magnet.Trackers)
			webSeeds = mergeStrings(torrent.URLList, magnet.WebSeeds)

		}

	} else if isHTTPURL(argument) {

		fmt.Printf("> Torrent URL: %s\n", argument)

		var torrentPath string
		var err error

		torrent, torrentPath, _, err = fetchTorrentURL(ctx, argument, settings.Directory, settings.Force, settings.Timeout)

		if err != nil {
			return err
		}

		fmt.Printf("> Downloaded torrent file: %s\n", torrentPath)
		fmt.Printf("> Info hash: %s\n", hex.EncodeToString(torrent.InfoHash[:]))

		trackerURLs = torrent.Trackers()

		if !settings.NoDefaultTrackers {
			trackerURLs = mergeStrings(trackerURLs, trackers.Trackers)
		}

		webSeeds = torrent.URLList

	} else if strings.Contains(argument, "://") {

		return fmt.Errorf("unsupported URL scheme: %s", argument)

	} else {

		var err error

		torrent, err = loadTorrentFile(argument)

		if err != nil {
			return err
		}

		fmt.Printf("> Torrent: %s\n", argument)
		fmt.Printf("> Info hash: %s\n", hex.EncodeToString(torrent.InfoHash[:]))

		trackerURLs = torrent.Trackers()

		if !settings.NoDefaultTrackers {
			trackerURLs = mergeStrings(trackerURLs, trackers.Trackers)
		}

		webSeeds = torrent.URLList

	}

	fmt.Printf("> Name: %s\n", torrent.Info.Name)
	fmt.Printf("> Size: %d bytes, %d pieces\n", torrent.TotalLength(), torrent.PieceCount())
	fmt.Printf("> Trackers: %d\n", len(trackerURLs))
	fmt.Printf("> Web seeds: %d\n", len(webSeeds))
	fmt.Printf("> Output directory: %s\n", settings.Directory)

	downloadOptions := downloader.Options{
		Dir:             settings.Directory,
		Force:           settings.Force,
		MaxPeers:        settings.MaxPeers,
		Timeout:         settings.Timeout,
		PeerID:          peerID,
		Port:            uint16(settings.Port),
		DisableWebSeeds: settings.NoWebSeeds,
		Verbose:         settings.Verbose,
		Logf: func(format string, args ...any) {
			fmt.Fprintf(os.Stderr, format+"\n", args...)
		},
	}

	download, err := downloader.New(torrent, trackerURLs, webSeeds, downloadOptions)

	if err != nil {
		return err
	}

	if err := download.Run(ctx); err != nil {
		return err
	}

	fmt.Println("> Download complete")
	fmt.Printf("> Elapsed: %s\n", time.Since(startedAt).Round(time.Second))

	for _, file := range torrent.Info.Files {

		if file.Padding {
			continue
		}

		fmt.Printf("  %s (%d bytes)\n", filepath.Join(torrent.RelativePath(file)...), file.Length)

	}

	return nil

}

func fetchMagnetMetadata(ctx context.Context, infoHash [20]byte, trackerURLs []string, peerID [20]byte, settings options) ([]byte, error) {

	fmt.Printf("> Fetching metadata from peers...\n")

	trackerTimeout := settings.Timeout

	if trackerTimeout > 6*time.Second {
		trackerTimeout = 6 * time.Second
	}

	request := trackers.AnnounceRequest{
		InfoHash:   infoHash,
		PeerID:     peerID,
		Port:       uint16(settings.Port),
		Uploaded:   0,
		Downloaded: 0,
		Left:       1,
		Event:      "started",
		NumWant:    200,
	}

	results := trackers.AnnounceAll(ctx, trackerURLs, request, trackerTimeout, 64)
	peers := trackers.MergePeers(results)

	successful := 0

	for _, result := range results {

		if result.Err != nil {

			if settings.Verbose {
				fmt.Fprintf(os.Stderr, "> Tracker %s failed: %v\n", result.Tracker, result.Err)
			}

			continue

		}

		successful++

		if settings.Verbose && result.Result != nil {
			fmt.Fprintf(os.Stderr, "> Tracker %s: %d peers\n", result.Tracker, len(result.Result.Peers))
		}

	}

	fmt.Printf("> Trackers: %d/%d responded, %d unique peers\n", successful, len(results), len(peers))

	if len(peers) == 0 {
		return nil, errors.New("no peers found, cannot download torrent metadata")
	}

	if len(peers) > 100 {
		peers = peers[:100]
	}

	dialTimeout := settings.Timeout

	if dialTimeout > 10*time.Second {
		dialTimeout = 10 * time.Second
	}

	workerContext, cancel := context.WithCancel(ctx)
	defer cancel()

	aggregator := &metadataProgress{}
	jobs := make(chan structs.Peer)
	resultsChannel := make(chan []byte, 1)

	var waitGroup sync.WaitGroup

	for index := 0; index < 16; index++ {

		waitGroup.Add(1)

		go func() {

			defer waitGroup.Done()

			for remotePeer := range jobs {

				attemptContext, attemptCancel := context.WithTimeout(workerContext, settings.Timeout)

				metadata, err := peer.FetchMetadataFromAddr(
					attemptContext,
					remotePeer.Addr(),
					infoHash,
					peerID,
					dialTimeout,
					peer.MaxMetadataSize,
					aggregator.Update,
				)

				attemptCancel()

				if err != nil {

					if settings.Verbose {
						fmt.Fprintf(os.Stderr, "> Peer %s: %v\n", remotePeer.Addr(), err)
					}

					continue

				}

				select {
				case resultsChannel <- metadata:
				default:
				}

				cancel()
				return

			}

		}()

	}

	go func() {

		defer close(jobs)

		for _, remotePeer := range peers {

			select {

			case jobs <- remotePeer:
			case <-workerContext.Done():
				return

			}

		}

	}()

	done := make(chan struct{})

	go func() {
		waitGroup.Wait()
		close(done)
	}()

	select {

	case metadata := <-resultsChannel:
		cancel()
		<-done
		aggregator.Finish()
		return metadata, nil

	case <-workerContext.Done():
		<-done

		select {
		case metadata := <-resultsChannel:
			aggregator.Finish()
			return metadata, nil
		default:
		}

		aggregator.Fail()

		if ctx.Err() != nil {
			return nil, ctx.Err()
		}

		return nil, errors.New("all peers failed to provide metadata")

	case <-done:

		select {
		case metadata := <-resultsChannel:
			aggregator.Finish()
			return metadata, nil
		default:
		}

		aggregator.Fail()

		if ctx.Err() != nil {
			return nil, ctx.Err()
		}

		return nil, errors.New("all peers failed to provide metadata")

	}

}

type metadataProgress struct {
	mutex sync.Mutex
	bar   *progress.Bar
}

func (progressState *metadataProgress) Update(done int, total int) {

	if total <= 0 {
		return
	}

	progressState.mutex.Lock()
	defer progressState.mutex.Unlock()

	if progressState.bar == nil || progressState.bar.Total == 0 {
		progressState.bar = progress.New("metadata", int64(total), "chunks", peer.MetadataPieceSize)
	}

	if int64(done) > progressState.bar.Current {
		progressState.bar.Set(int64(done))
	}

}

func (progressState *metadataProgress) Finish() {

	progressState.mutex.Lock()
	defer progressState.mutex.Unlock()

	if progressState.bar != nil {
		progressState.bar.Finish()
	}

}

func (progressState *metadataProgress) Fail() {

	progressState.mutex.Lock()
	defer progressState.mutex.Unlock()

	if progressState.bar != nil {
		progressState.bar.Fail()
	}

}

func findMatchingTorrent(directory string, infoHash [20]byte) (string, *structs.Torrent, error) {

	entries, err := os.ReadDir(directory)

	if err != nil {
		return "", nil, err
	}

	for _, entry := range entries {

		if entry.IsDir() {
			continue
		}

		if !strings.HasSuffix(strings.ToLower(entry.Name()), ".torrent") {
			continue
		}

		fullPath := filepath.Join(directory, entry.Name())
		torrent, err := loadTorrentFile(fullPath)

		if err != nil {
			continue
		}

		if torrent.InfoHash == infoHash {
			return fullPath, torrent, nil
		}

	}

	return "", nil, nil

}

const maxTorrentFileSize int64 = 64 << 20

type progressWriter struct {
	writer io.Writer
	bar    *progress.Bar
}

func (writer *progressWriter) Write(data []byte) (int, error) {

	count, err := writer.writer.Write(data)

	if count > 0 {
		writer.bar.Add(int64(count))
	}

	return count, err

}

func isHTTPURL(value string) bool {

	value = strings.ToLower(strings.TrimSpace(value))

	return strings.HasPrefix(value, "http://") || strings.HasPrefix(value, "https://")

}

func fetchTorrentURL(ctx context.Context, rawURL string, directory string, force bool, timeout time.Duration) (*structs.Torrent, string, []byte, error) {

	parsedURL, err := url.Parse(strings.TrimSpace(rawURL))

	if err != nil {
		return nil, "", nil, fmt.Errorf("invalid torrent URL: %w", err)
	}

	scheme := strings.ToLower(parsedURL.Scheme)

	if scheme != "http" && scheme != "https" {
		return nil, "", nil, fmt.Errorf("unsupported torrent URL scheme: %s", parsedURL.Scheme)
	}

	if directory == "" {
		directory = "."
	}

	if err := os.MkdirAll(directory, 0755); err != nil {
		return nil, "", nil, fmt.Errorf("cannot create output directory: %w", err)
	}

	if timeout <= 0 {
		timeout = 30 * time.Second
	}

	request, err := http.NewRequestWithContext(ctx, "GET", parsedURL.String(), nil)

	if err != nil {
		return nil, "", nil, fmt.Errorf("cannot create torrent URL request: %w", err)
	}

	request.Header.Set("User-Agent", "torrent-dl/1.0")
	request.Header.Set("Accept", "application/x-bittorrent, application/octet-stream, */*")
	request.Header.Set("Accept-Encoding", "identity")

	client := &http.Client{Timeout: timeout}
	response, err := client.Do(request)

	if err != nil {
		return nil, "", nil, fmt.Errorf("cannot download torrent file: %w", err)
	}

	defer response.Body.Close()

	if response.StatusCode != http.StatusOK {

		body, _ := io.ReadAll(io.LimitReader(response.Body, 512))
		message := strings.TrimSpace(string(body))

		if message != "" {
			return nil, "", nil, fmt.Errorf("torrent URL returned HTTP status %d: %s", response.StatusCode, message)
		}

		return nil, "", nil, fmt.Errorf("torrent URL returned HTTP status %d", response.StatusCode)

	}

	if response.ContentLength > maxTorrentFileSize {
		return nil, "", nil, fmt.Errorf("torrent file is too large: %d bytes", response.ContentLength)
	}

	tempFile, err := os.CreateTemp(directory, ".torrent-dl-*.part")

	if err != nil {
		return nil, "", nil, fmt.Errorf("cannot create temporary torrent file: %w", err)
	}

	tempPath := tempFile.Name()

	defer os.Remove(tempPath)

	bar := progress.New("torrent", response.ContentLength, "bytes", 1)
	writer := &progressWriter{writer: tempFile, bar: bar}

	written, err := io.Copy(writer, io.LimitReader(response.Body, maxTorrentFileSize+1))

	if err != nil {
		tempFile.Close()
		bar.Fail()
		return nil, "", nil, fmt.Errorf("cannot download torrent file: %w", err)
	}

	if written > maxTorrentFileSize {
		tempFile.Close()
		bar.Fail()
		return nil, "", nil, fmt.Errorf("torrent file is too large")
	}

	if err := tempFile.Close(); err != nil {
		bar.Fail()
		return nil, "", nil, fmt.Errorf("cannot close temporary torrent file: %w", err)
	}

	if bar.Total <= 0 && written > 0 {
		bar.SetTotal(written)
	}

	bar.Finish()

	data, err := os.ReadFile(tempPath)

	if err != nil {
		return nil, "", nil, fmt.Errorf("cannot read downloaded torrent file: %w", err)
	}

	torrent, err := structs.ParseTorrent(data)

	if err != nil {
		return nil, "", nil, fmt.Errorf("downloaded file is not a valid .torrent: %w", err)
	}

	path, err := writeTorrentFile(directory, torrent, data, force)

	if err != nil {
		return nil, "", nil, err
	}

	return torrent, path, data, nil

}

func loadTorrentFile(path string) (*structs.Torrent, error) {

	data, err := os.ReadFile(path)

	if err != nil {
		return nil, fmt.Errorf("cannot read torrent file: %w", err)
	}

	torrent, err := structs.ParseTorrent(data)

	if err != nil {
		return nil, fmt.Errorf("cannot parse torrent file: %w", err)
	}

	return torrent, nil

}

func writeTorrentFile(directory string, torrent *structs.Torrent, data []byte, force bool) (string, error) {

	name := structs.SafeFilename(torrent.Info.Name)

	if name == "" {
		name = hex.EncodeToString(torrent.InfoHash[:])
	}

	path := filepath.Join(directory, name+".torrent")

	if _, statError := os.Stat(path); statError == nil {

		existing, loadError := loadTorrentFile(path)

		if loadError == nil && existing.InfoHash == torrent.InfoHash {
			return path, nil
		}

		if !force {

			if loadError != nil {
				return "", fmt.Errorf("torrent file already exists and cannot be parsed: %s", path)
			}

			return "", fmt.Errorf("torrent file already exists with a different info hash: %s", path)

		}

	}

	if err := os.WriteFile(path, data, 0644); err != nil {
		return "", fmt.Errorf("cannot write torrent file: %w", err)
	}

	return path, nil

}

func mergeStrings(groups ...[]string) []string {

	result := make([]string, 0)
	seen := make(map[string]bool)

	for _, group := range groups {

		for _, value := range group {

			value = strings.TrimSpace(value)

			if value == "" || seen[value] {
				continue
			}

			seen[value] = true
			result = append(result, value)

		}

	}

	return result

}

func newPeerID() [20]byte {

	var peerID [20]byte

	copy(peerID[:8], "-TD0001-")

	const alphabet = "0123456789abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ"

	var randomBytes [12]byte

	if _, err := rand.Read(randomBytes[:]); err != nil {
		copy(peerID[8:], []byte("000000000000"))
		return peerID
	}

	for index := 0; index < len(randomBytes); index++ {
		peerID[8+index] = alphabet[int(randomBytes[index])%len(alphabet)]
	}

	return peerID

}
