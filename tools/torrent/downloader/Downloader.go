package downloader

import "context"
import "crypto/sha1"
import "encoding/binary"
import "errors"
import "fmt"
import "net"
import "strings"
import "sync"
import "time"
import "torrent/peer"
import "torrent/progress"
import "torrent/structs"
import "torrent/trackers"

type Options struct {
	Dir             string
	Force           bool
	MaxPeers        int
	Timeout         time.Duration
	PeerID          [20]byte
	Port            uint16
	DisableWebSeeds bool
	WebSeedWorkers  int
	Verbose         bool
	Logf            func(format string, args ...any)
}

type Downloader struct {
	Torrent  *structs.Torrent
	Trackers []string
	WebSeeds []string
	Options  Options
	Pieces   *PieceManager

	mutex        sync.Mutex
	output       *Output
	peerQueue    chan string
	active       map[string]bool
	attempts     map[string]int
	connections  map[net.Conn]bool
	lastProgress time.Time
	failure      error
	done         chan struct{}
	doneOnce     sync.Once
	progress     *progress.Bar
	ctx          context.Context
	cancel       context.CancelFunc
	waitGroup    sync.WaitGroup
}

func New(torrent *structs.Torrent, trackerURLs []string, webSeeds []string, options Options) (*Downloader, error) {

	if torrent == nil {
		return nil, errors.New("downloader: nil torrent")
	}

	if options.Dir == "" {
		options.Dir = "."
	}

	if options.MaxPeers <= 0 {
		options.MaxPeers = 50
	}

	if options.Timeout <= 0 {
		options.Timeout = 30 * time.Second
	}

	if options.Port == 0 {
		options.Port = 6881
	}

	if options.WebSeedWorkers <= 0 {
		options.WebSeedWorkers = 4
	}

	if options.Logf == nil {
		options.Logf = func(format string, args ...any) {}
	}

	pieces, err := NewPieceManager(torrent)

	if err != nil {
		return nil, err
	}

	return &Downloader{
		Torrent:     torrent,
		Trackers:    uniqueStrings(trackerURLs),
		WebSeeds:    uniqueStrings(webSeeds),
		Options:     options,
		Pieces:      pieces,
		peerQueue:   make(chan string, 4096),
		active:      make(map[string]bool),
		attempts:    make(map[string]int),
		connections: make(map[net.Conn]bool),
	}, nil

}

func (downloader *Downloader) Run(ctx context.Context) error {

	if ctx == nil {
		ctx = context.Background()
	}

	downloader.ctx, downloader.cancel = context.WithCancel(ctx)
	defer downloader.cancel()

	downloader.done = make(chan struct{})
	downloader.lastProgress = time.Now()

	output, err := OpenOutput(downloader.Torrent, downloader.Options.Dir, downloader.Options.Force)

	if err != nil {
		return err
	}

	downloader.output = output
	defer output.Close(false)

	if output.HasData() {

		verifyBar := progress.New("verify", int64(downloader.Pieces.Total()), "chunks", downloader.Pieces.PieceLength())

		if err := output.Verify(downloader.Pieces, verifyBar); err != nil {
			verifyBar.Fail()
			return err
		}

		verifyBar.Finish()

	}

	downloader.progress = progress.New("pieces", int64(downloader.Pieces.Total()), "chunks", downloader.Pieces.PieceLength())
	downloader.progress.Set(int64(downloader.Pieces.Completed()))

	if downloader.Pieces.IsComplete() {
		downloader.progress.Finish()
		return downloader.finishSuccess()
	}

	if len(downloader.Trackers) == 0 && (downloader.Options.DisableWebSeeds || len(downloader.WebSeeds) == 0) {
		downloader.progress.Fail()
		return errors.New("no trackers or web seeds available")
	}

	downloader.announceEvent(downloader.ctx, "started")

	if err := downloader.ctx.Err(); err != nil {
		downloader.progress.Fail()
		return err
	}

	if !downloader.Options.DisableWebSeeds && len(downloader.WebSeeds) > 0 {

		downloader.debugf("> Web seed phase with %d seed URLs", len(downloader.WebSeeds))
		downloader.runWebSeeds(downloader.ctx)
		downloader.debugf("> Web seed phase finished, %d pieces remaining", downloader.Pieces.Missing())

		if failure := downloader.failureError(); failure != nil {
			downloader.progress.Fail()
			return failure
		}

		if downloader.Pieces.IsComplete() {
			return downloader.finishSuccess()
		}

	}

	for index := 0; index < downloader.Options.MaxPeers; index++ {
		downloader.waitGroup.Add(1)
		go downloader.peerWorker()
	}

	downloader.waitGroup.Add(1)
	go downloader.trackerLoop()

	downloader.waitGroup.Add(1)
	go downloader.idleMonitor()

	select {

	case <-downloader.done:
		downloader.cancel()
		downloader.closeConnections()
		downloader.waitGroup.Wait()
		return downloader.finishSuccess()

	case <-downloader.ctx.Done():
		downloader.closeConnections()
		downloader.waitGroup.Wait()
		downloader.progress.Fail()

		if failure := downloader.failureError(); failure != nil {
			return failure
		}

		return downloader.ctx.Err()

	}

}

func (downloader *Downloader) announceEvent(ctx context.Context, event string) {

	_, _, err := downloader.announce(ctx, event, true)

	if err != nil && downloader.Options.Verbose {
		downloader.logf("> Tracker announce failed: %v", err)
	}

}

func (downloader *Downloader) announce(ctx context.Context, event string, addPeers bool) ([]structs.Peer, time.Duration, error) {

	if len(downloader.Trackers) == 0 {
		return nil, 0, nil
	}

	timeout := downloader.Options.Timeout

	if timeout > 6*time.Second {
		timeout = 6 * time.Second
	}

	completedBytes := downloader.Pieces.CompletedBytes()

	request := trackers.AnnounceRequest{
		InfoHash:   downloader.Torrent.InfoHash,
		PeerID:     downloader.Options.PeerID,
		Port:       downloader.Options.Port,
		Uploaded:   0,
		Downloaded: completedBytes,
		Left:       downloader.Pieces.TotalBytes() - completedBytes,
		Event:      event,
		NumWant:    200,
	}

	results := trackers.AnnounceAll(ctx, downloader.Trackers, request, timeout, 64)
	peers := trackers.MergePeers(results)

	var interval time.Duration

	for _, result := range results {

		if result.Err != nil {

			if downloader.Options.Verbose {
				downloader.logf("> Tracker %s failed: %v", result.Tracker, result.Err)
			}

			continue

		}

		if result.Result != nil {

			if downloader.Options.Verbose {
				downloader.logf("> Tracker %s: %d peers", result.Tracker, len(result.Result.Peers))
			}

			if result.Result.Interval > 0 && (interval == 0 || result.Result.Interval < interval) {
				interval = result.Result.Interval
			}

		}

	}

	if addPeers {
		downloader.addPeers(peers)
	}

	return peers, interval, nil

}

func (downloader *Downloader) addPeers(peers []structs.Peer) {

	for _, remotePeer := range peers {

		address := remotePeer.Addr()

		if address != "" {
			downloader.enqueue(address)
		}

	}

}

func (downloader *Downloader) enqueue(address string) {

	downloader.mutex.Lock()

	if downloader.active[address] || downloader.attempts[address] >= 5 {
		downloader.mutex.Unlock()
		return
	}

	downloader.attempts[address]++
	downloader.mutex.Unlock()

	select {

	case downloader.peerQueue <- address:
	case <-downloader.ctx.Done():
	default:
	}

}

func (downloader *Downloader) peerWorker() {

	defer downloader.waitGroup.Done()

	for {

		select {

		case <-downloader.done:
			return

		case <-downloader.ctx.Done():
			return

		case address := <-downloader.peerQueue:

			downloader.mutex.Lock()
			downloader.active[address] = true
			downloader.mutex.Unlock()

			err := downloader.runPeerSession(downloader.ctx, address)

			downloader.mutex.Lock()
			delete(downloader.active, address)
			downloader.mutex.Unlock()

			if err != nil && !downloader.Pieces.IsComplete() && downloader.ctx.Err() == nil {

				downloader.debugf("> Peer %s: %v", address, err)

				select {

				case <-downloader.done:
					return

				case <-downloader.ctx.Done():
					return

				case <-time.After(2 * time.Second):
					downloader.enqueue(address)

				}

			}

		}

	}

}

func (downloader *Downloader) runPeerSession(ctx context.Context, address string) error {

	dialer := net.Dialer{Timeout: downloader.Options.Timeout}
	connection, err := dialer.DialContext(ctx, "tcp", address)

	if err != nil {
		return fmt.Errorf("cannot connect: %w", err)
	}

	defer connection.Close()

	downloader.registerConnection(connection)
	defer downloader.unregisterConnection(connection)
	defer downloader.Pieces.ReleaseOwner(address)

	handshake := peer.NewHandshake(downloader.Torrent.InfoHash, downloader.Options.PeerID)

	if err := handshake.Write(connection); err != nil {
		return fmt.Errorf("cannot send handshake: %w", err)
	}

	remoteHandshake, err := peer.ReadHandshake(connection)

	if err != nil {
		return err
	}

	if remoteHandshake.InfoHash != downloader.Torrent.InfoHash {
		return errors.New("remote info hash mismatch")
	}

	if err := peer.WriteMessage(connection, peer.MsgInterested, nil); err != nil {
		return fmt.Errorf("cannot send interested: %w", err)
	}

	remotePieces := make([]bool, downloader.Pieces.Total())
	choked := true
	var current *PieceInfo

	requestMore := func() error {

		if current == nil || choked {
			return nil
		}

		requests := downloader.Pieces.NextBlocks(address, current.Index, 16)

		for _, request := range requests {

			payload := make([]byte, 12)
			binary.BigEndian.PutUint32(payload[0:4], uint32(request.Piece))
			binary.BigEndian.PutUint32(payload[4:8], uint32(request.Begin))
			binary.BigEndian.PutUint32(payload[8:12], uint32(request.Length))

			if err := peer.WriteMessage(connection, peer.MsgRequest, payload); err != nil {
				return fmt.Errorf("cannot send request: %w", err)
			}

		}

		return nil

	}

	assignPiece := func() error {

		if current != nil || choked {
			return nil
		}

		piece, available := downloader.Pieces.NextPiece(address, func(index int) bool {
			return remotePieces[index]
		})

		if !available {
			return nil
		}

		current = piece

		return requestMore()

	}

	for {

		if downloader.Pieces.IsComplete() {
			return nil
		}

		if ctx.Err() != nil {
			return ctx.Err()
		}

		if current != nil {
			connection.SetReadDeadline(time.Now().Add(downloader.Options.Timeout))
		} else if choked {
			connection.SetReadDeadline(time.Now().Add(2 * time.Minute))
		} else {
			connection.SetReadDeadline(time.Now().Add(5 * time.Second))
		}

		message, err := peer.ReadMessage(connection)

		if err != nil {

			if netError, ok := err.(net.Error); ok && netError.Timeout() {

				if current != nil {
					return fmt.Errorf("timeout while downloading piece %d", current.Index)
				}

				if err := assignPiece(); err != nil {
					return err
				}

				continue

			}

			return err

		}

		switch message.ID {

		case peer.MsgKeepAlive:
			continue

		case peer.MsgChoke:

			choked = true

			if current != nil {
				downloader.Pieces.ReleaseOwner(address)
				current = nil
			}

		case peer.MsgUnchoke:

			choked = false

			if err := assignPiece(); err != nil {
				return err
			}

		case peer.MsgHave:

			if len(message.Payload) < 4 {
				return errors.New("invalid have message")
			}

			index := int(binary.BigEndian.Uint32(message.Payload[0:4]))

			if index >= 0 && index < len(remotePieces) {
				remotePieces[index] = true
			}

			if current == nil {
				if err := assignPiece(); err != nil {
					return err
				}
			}

		case peer.MsgBitfield:

			required := (len(remotePieces) + 7) / 8

			if len(message.Payload) < required {
				return errors.New("invalid bitfield message")
			}

			for index := 0; index < len(remotePieces); index++ {

				if message.Payload[index/8]&(0x80>>uint(index%8)) != 0 {
					remotePieces[index] = true
				}

			}

			if current == nil {
				if err := assignPiece(); err != nil {
					return err
				}
			}

		case peer.MsgPiece:

			if len(message.Payload) < 8 {
				return errors.New("invalid piece message")
			}

			index := int(binary.BigEndian.Uint32(message.Payload[0:4]))
			begin := int(binary.BigEndian.Uint32(message.Payload[4:8]))
			data := message.Payload[8:]

			if current == nil || index != current.Index {
				continue
			}

			complete, pieceData, err := downloader.Pieces.OnBlock(address, index, begin, data)

			if err != nil {
				return err
			}

			if complete {

				if sha1.Sum(pieceData) != current.Hash {
					downloader.Pieces.MarkMissing(index)
					return fmt.Errorf("piece %d hash mismatch", index)
				}

				if err := downloader.output.WritePiece(index, pieceData); err != nil {
					downloader.setFailure(err)
					return err
				}

				if err := downloader.Pieces.MarkVerified(index); err != nil {
					downloader.setFailure(err)
					return err
				}

				downloader.progress.Add(1)
				downloader.noteProgress()
				current = nil

				if downloader.Pieces.IsComplete() {
					downloader.complete()
					return nil
				}

				if err := assignPiece(); err != nil {
					return err
				}

			} else {

				if err := requestMore(); err != nil {
					return err
				}

			}

		case peer.MsgRequest:
			// Leech-only mode: never upload pieces.
			continue

		case peer.MsgCancel:
			continue

		case peer.MsgExtended:
			continue

		default:
			continue

		}

	}

}

func (downloader *Downloader) trackerLoop() {

	defer downloader.waitGroup.Done()

	ticker := time.NewTicker(60 * time.Second)
	defer ticker.Stop()

	for {

		select {

		case <-downloader.done:
			return

		case <-downloader.ctx.Done():
			return

		case <-ticker.C:
			downloader.announceEvent(downloader.ctx, "")

		}

	}

}

func (downloader *Downloader) idleMonitor() {

	defer downloader.waitGroup.Done()

	ticker := time.NewTicker(5 * time.Second)
	defer ticker.Stop()

	idleTimeout := downloader.Options.Timeout * 2

	if idleTimeout < 60*time.Second {
		idleTimeout = 60 * time.Second
	}

	for {

		select {

		case <-downloader.done:
			return

		case <-downloader.ctx.Done():
			return

		case <-ticker.C:

			if downloader.Pieces.IsComplete() {
				return
			}

			downloader.mutex.Lock()
			active := len(downloader.active)
			queued := len(downloader.peerQueue)
			lastProgress := downloader.lastProgress
			downloader.mutex.Unlock()

			if active == 0 && queued == 0 && time.Since(lastProgress) > idleTimeout {
				downloader.setFailure(errors.New("no peers available or all peers stalled"))
				return
			}

		}

	}

}

func (downloader *Downloader) runWebSeeds(ctx context.Context) {

	missing := downloader.Pieces.MissingPieces()

	if len(missing) == 0 {
		return
	}

	webSeed := NewWebSeed(downloader.Torrent, downloader.WebSeeds, downloader.Options.Timeout)

	if !webSeed.HasURLs() {
		return
	}

	workers := downloader.Options.WebSeedWorkers

	if workers > len(missing) {
		workers = len(missing)
	}

	jobs := make(chan PieceInfo)
	var waitGroup sync.WaitGroup

	for index := 0; index < workers; index++ {

		waitGroup.Add(1)

		go func() {

			defer waitGroup.Done()

			for piece := range jobs {

				data, err := webSeed.DownloadPiece(ctx, piece.Index)

				if err != nil {
					downloader.debugf("> Web seed piece %d failed: %v", piece.Index, err)
					continue
				}

				if sha1.Sum(data) != piece.Hash {
					downloader.debugf("> Web seed piece %d hash mismatch", piece.Index)
					continue
				}

				if err := downloader.output.WritePiece(piece.Index, data); err != nil {
					downloader.setFailure(err)
					return
				}

				if err := downloader.Pieces.MarkVerified(piece.Index); err != nil {
					downloader.setFailure(err)
					return
				}

				downloader.progress.Add(1)
				downloader.noteProgress()

			}

		}()

	}

	for _, piece := range missing {

		select {

		case jobs <- piece:
		case <-ctx.Done():
			close(jobs)
			waitGroup.Wait()
			return

		}

	}

	close(jobs)
	waitGroup.Wait()

}

func (downloader *Downloader) finishSuccess() error {

	downloader.progress.Finish()

	if err := downloader.output.Close(true); err != nil {
		return err
	}

	announceContext, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	downloader.announce(announceContext, "completed", false)
	downloader.announce(announceContext, "stopped", false)

	return nil

}

func (downloader *Downloader) complete() {

	downloader.doneOnce.Do(func() {
		close(downloader.done)
	})

}

func (downloader *Downloader) setFailure(err error) {

	if err == nil {
		return
	}

	downloader.mutex.Lock()

	if downloader.failure == nil {
		downloader.failure = err
	}

	downloader.mutex.Unlock()

	if downloader.cancel != nil {
		downloader.cancel()
	}

}

func (downloader *Downloader) failureError() error {

	downloader.mutex.Lock()
	defer downloader.mutex.Unlock()

	return downloader.failure

}

func (downloader *Downloader) noteProgress() {

	downloader.mutex.Lock()
	downloader.lastProgress = time.Now()
	downloader.mutex.Unlock()

}

func (downloader *Downloader) registerConnection(connection net.Conn) {

	downloader.mutex.Lock()
	downloader.connections[connection] = true
	downloader.mutex.Unlock()

}

func (downloader *Downloader) unregisterConnection(connection net.Conn) {

	downloader.mutex.Lock()
	delete(downloader.connections, connection)
	downloader.mutex.Unlock()

}

func (downloader *Downloader) closeConnections() {

	downloader.mutex.Lock()
	connections := make([]net.Conn, 0, len(downloader.connections))

	for connection := range downloader.connections {
		connections = append(connections, connection)
	}

	downloader.mutex.Unlock()

	for _, connection := range connections {
		connection.Close()
	}

}

func (downloader *Downloader) logf(format string, args ...any) {

	downloader.Options.Logf(format, args...)

}

func (downloader *Downloader) debugf(format string, args ...any) {

	if downloader.Options.Verbose {
		downloader.Options.Logf(format, args...)
	}

}

func uniqueStrings(values []string) []string {

	result := make([]string, 0)

	for _, value := range values {

		value = strings.TrimSpace(value)

		if value == "" {
			continue
		}

		found := false

		for _, existing := range result {
			if existing == value {
				found = true
				break
			}
		}

		if !found {
			result = append(result, value)
		}

	}

	return result

}
