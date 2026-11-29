package downloader

import "errors"
import "fmt"
import "sync"
import "time"
import "torrent/structs"

const BlockSize = 16 * 1024

type PieceState uint8

const (
	PieceMissing PieceState = iota
	PieceActive
	PieceComplete
)

type Piece struct {
	Index        int
	Length       int
	Hash         [20]byte
	State        PieceState
	Ready        bool
	Owner        string
	Buffer       []byte
	Received     []bool
	Requested    []bool
	LastActivity time.Time
}

type PieceInfo struct {
	Index  int
	Length int
	Hash   [20]byte
}

type BlockRequest struct {
	Piece  int
	Begin  int
	Length int
}

type PieceManager struct {
	mutex          sync.Mutex
	pieces         []*Piece
	pieceLength    int64
	totalBytes     int64
	completedBytes int64
	completed      int
}

func NewPieceManager(torrent *structs.Torrent) (*PieceManager, error) {

	if torrent == nil {
		return nil, errors.New("downloader: nil torrent")
	}

	manager := &PieceManager{
		pieceLength: torrent.Info.PieceLength,
		totalBytes:  torrent.TotalLength(),
	}

	count := torrent.PieceCount()
	manager.pieces = make([]*Piece, 0, count)

	for index := 0; index < count; index++ {

		hash, err := torrent.PieceHash(index)

		if err != nil {
			return nil, err
		}

		length := int(torrent.PieceSize(index))
		blocks := (length + BlockSize - 1) / BlockSize

		manager.pieces = append(manager.pieces, &Piece{
			Index:     index,
			Length:    length,
			Hash:      hash,
			State:     PieceMissing,
			Received:  make([]bool, blocks),
			Requested: make([]bool, blocks),
		})

	}

	return manager, nil

}

func (manager *PieceManager) Total() int {

	return len(manager.pieces)

}

func (manager *PieceManager) TotalBytes() int64 {

	return manager.totalBytes

}

func (manager *PieceManager) PieceLength() int64 {

	return manager.pieceLength

}

func (manager *PieceManager) Completed() int {

	manager.mutex.Lock()
	defer manager.mutex.Unlock()

	return manager.completed

}

func (manager *PieceManager) CompletedBytes() int64 {

	manager.mutex.Lock()
	defer manager.mutex.Unlock()

	return manager.completedBytes

}

func (manager *PieceManager) Missing() int {

	manager.mutex.Lock()
	defer manager.mutex.Unlock()

	return len(manager.pieces) - manager.completed

}

func (manager *PieceManager) IsComplete() bool {

	manager.mutex.Lock()
	defer manager.mutex.Unlock()

	return manager.completed == len(manager.pieces)

}

func (manager *PieceManager) MissingPieces() []PieceInfo {

	manager.mutex.Lock()
	defer manager.mutex.Unlock()

	result := make([]PieceInfo, 0)

	for _, piece := range manager.pieces {

		if piece.State == PieceMissing {
			result = append(result, PieceInfo{Index: piece.Index, Length: piece.Length, Hash: piece.Hash})
		}

	}

	return result

}

func (manager *PieceManager) NextPiece(owner string, has func(int) bool) (*PieceInfo, bool) {

	manager.mutex.Lock()
	defer manager.mutex.Unlock()

	for _, piece := range manager.pieces {

		if piece.State != PieceMissing || piece.Owner != "" {
			continue
		}

		if has != nil && !has(piece.Index) {
			continue
		}

		piece.State = PieceActive
		piece.Owner = owner
		piece.Ready = false
		piece.Buffer = make([]byte, piece.Length)
		piece.Received = make([]bool, len(piece.Received))
		piece.Requested = make([]bool, len(piece.Requested))
		piece.LastActivity = time.Now()

		return &PieceInfo{Index: piece.Index, Length: piece.Length, Hash: piece.Hash}, true

	}

	return nil, false

}

func (manager *PieceManager) NextBlocks(owner string, index int, maximum int) []BlockRequest {

	manager.mutex.Lock()
	defer manager.mutex.Unlock()

	if maximum <= 0 {
		return nil
	}

	piece := manager.piece(index)

	if piece == nil || piece.State != PieceActive || piece.Owner != owner || piece.Ready {
		return nil
	}

	requests := make([]BlockRequest, 0, maximum)

	for blockIndex := 0; blockIndex < len(piece.Requested) && len(requests) < maximum; blockIndex++ {

		if piece.Requested[blockIndex] || piece.Received[blockIndex] {
			continue
		}

		begin := blockIndex * BlockSize
		length := BlockSize

		if begin+length > piece.Length {
			length = piece.Length - begin
		}

		piece.Requested[blockIndex] = true
		piece.LastActivity = time.Now()

		requests = append(requests, BlockRequest{Piece: index, Begin: begin, Length: length})

	}

	return requests

}

func (manager *PieceManager) OnBlock(owner string, index int, begin int, data []byte) (bool, []byte, error) {

	manager.mutex.Lock()
	defer manager.mutex.Unlock()

	piece := manager.piece(index)

	if piece == nil {
		return false, nil, fmt.Errorf("downloader: unknown piece %d", index)
	}

	if piece.State != PieceActive {
		return false, nil, fmt.Errorf("downloader: piece %d is not active", index)
	}

	if piece.Owner != owner {
		return false, nil, fmt.Errorf("downloader: piece %d is owned by another peer", index)
	}

	if piece.Ready {
		return false, nil, nil
	}

	if begin < 0 || begin >= piece.Length || len(data) == 0 || begin+len(data) > piece.Length {
		return false, nil, fmt.Errorf("downloader: invalid block range %d+%d for piece %d", begin, len(data), index)
	}

	if begin%BlockSize != 0 {
		return false, nil, fmt.Errorf("downloader: unaligned block begin %d for piece %d", begin, index)
	}

	blockIndex := begin / BlockSize

	if blockIndex < 0 || blockIndex >= len(piece.Received) {
		return false, nil, fmt.Errorf("downloader: block index %d out of range for piece %d", blockIndex, index)
	}

	if piece.Received[blockIndex] {
		return false, nil, nil
	}

	copy(piece.Buffer[begin:], data)
	piece.Received[blockIndex] = true
	piece.LastActivity = time.Now()

	complete := true

	for _, received := range piece.Received {
		if !received {
			complete = false
			break
		}
	}

	if complete {
		piece.Ready = true
	}

	return complete, piece.Buffer, nil

}

func (manager *PieceManager) MarkVerified(index int) error {

	manager.mutex.Lock()
	defer manager.mutex.Unlock()

	piece := manager.piece(index)

	if piece == nil {
		return fmt.Errorf("downloader: unknown piece %d", index)
	}

	if piece.State == PieceComplete {
		return nil
	}

	if piece.State != PieceActive && piece.State != PieceMissing {
		return fmt.Errorf("downloader: piece %d has invalid state %d", index, piece.State)
	}

	piece.State = PieceComplete
	piece.Ready = false
	piece.Owner = ""
	piece.Buffer = nil
	piece.Received = nil
	piece.Requested = nil
	manager.completed++
	manager.completedBytes += int64(piece.Length)

	return nil

}

func (manager *PieceManager) MarkMissing(index int) {

	manager.mutex.Lock()
	defer manager.mutex.Unlock()

	piece := manager.piece(index)

	if piece == nil || piece.State == PieceComplete {
		return
	}

	manager.resetPiece(piece)

}

func (manager *PieceManager) ReleaseOwner(owner string) {

	manager.mutex.Lock()
	defer manager.mutex.Unlock()

	for _, piece := range manager.pieces {

		if piece.Owner == owner && !piece.Ready {
			manager.resetPiece(piece)
		}

	}

}

func (manager *PieceManager) resetPiece(piece *Piece) {

	piece.State = PieceMissing
	piece.Ready = false
	piece.Owner = ""
	piece.Buffer = nil
	piece.Received = make([]bool, len(piece.Received))
	piece.Requested = make([]bool, len(piece.Requested))
	piece.LastActivity = time.Time{}

}

func (manager *PieceManager) piece(index int) *Piece {

	if index < 0 || index >= len(manager.pieces) {
		return nil
	}

	return manager.pieces[index]

}
