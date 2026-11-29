package structs

import "crypto/sha1"
import "errors"
import "fmt"
import "math"
import "slices"
import "strings"
import "torrent/parsers/bencode"

type Torrent struct {
	Announce     string
	AnnounceList [][]string
	Comment      string
	CreatedBy    string
	CreationDate int64
	Encoding     string
	URLList      []string
	Info         Info
	InfoHash     [20]byte
	RawInfo      []byte
	Raw          []byte
}

type Info struct {
	Name        string
	PieceLength int64
	Pieces      []byte
	Private     bool
	Files       []TorrentFile
	Length      int64
	SingleFile  bool
	Source      string
}

func ParseTorrent(data []byte) (*Torrent, error) {

	if len(data) == 0 {
		return nil, errors.New("torrent: empty file")
	}

	root, err := bencode.Decode(data)

	if err != nil {
		return nil, fmt.Errorf("torrent: %w", err)
	}

	if root.Kind != bencode.KindDictionary {
		return nil, errors.New("torrent: root value is not a dictionary")
	}

	torrent := &Torrent{Raw: data}

	torrent.Announce = optionalString(root.Get("announce"))
	torrent.Comment = optionalString(root.Get("comment"))
	torrent.CreatedBy = optionalString(root.Get("created by"))
	torrent.Encoding = optionalString(root.Get("encoding"))

	if value := root.Get("creation date"); value != nil {

		if value.Kind != bencode.KindInteger {
			return nil, errors.New("torrent: creation date is not an integer")
		}

		torrent.CreationDate = value.Int

	}

	torrent.AnnounceList, err = parseAnnounceList(root.Get("announce-list"))

	if err != nil {
		return nil, err
	}

	torrent.URLList, err = parseURLList(root.Get("url-list"))

	if err != nil {
		return nil, err
	}

	infoValue := root.Get("info")

	if infoValue == nil {
		return nil, errors.New("torrent: missing info dictionary")
	}

	if infoValue.Kind != bencode.KindDictionary {
		return nil, errors.New("torrent: info value is not a dictionary")
	}

	if len(infoValue.Raw) == 0 {
		return nil, errors.New("torrent: info dictionary has no raw representation")
	}

	torrent.RawInfo = infoValue.Raw
	torrent.InfoHash = sha1.Sum(torrent.RawInfo)

	if err := torrent.parseInfo(infoValue); err != nil {
		return nil, err
	}

	return torrent, nil

}

func (torrent *Torrent) parseInfo(infoValue *bencode.Value) error {

	name := optionalString(infoValue.Get("name.utf-8"))

	if name == "" {
		name = optionalString(infoValue.Get("name"))
	}

	if name == "" {
		return errors.New("torrent: info has no name")
	}

	if err := ValidatePathComponent(name); err != nil {
		return fmt.Errorf("torrent: invalid info name: %w", err)
	}

	pieceLengthValue := infoValue.Get("piece length")

	if pieceLengthValue == nil || pieceLengthValue.Kind != bencode.KindInteger {
		return errors.New("torrent: missing or invalid piece length")
	}

	if pieceLengthValue.Int <= 0 {
		return errors.New("torrent: piece length must be greater than zero")
	}

	if pieceLengthValue.Int > math.MaxInt32 {
		return errors.New("torrent: piece length is unreasonably large")
	}

	piecesValue := infoValue.Get("pieces")

	if piecesValue == nil || piecesValue.Kind != bencode.KindString {
		return errors.New("torrent: missing or invalid pieces")
	}

	if len(piecesValue.Bytes)%sha1.Size != 0 {
		return errors.New("torrent: pieces length is not divisible by 20")
	}

	torrent.Info = Info{
		Name:        name,
		PieceLength: pieceLengthValue.Int,
		Pieces:      piecesValue.Bytes,
		SingleFile:  true,
	}

	if privateValue := infoValue.Get("private"); privateValue != nil {

		if privateValue.Kind != bencode.KindInteger {
			return errors.New("torrent: private value is not an integer")
		}

		torrent.Info.Private = privateValue.Int != 0

	}

	torrent.Info.Source = optionalString(infoValue.Get("source"))

	filesValue := infoValue.Get("files")

	var total int64
	var files []TorrentFile

	if filesValue != nil {

		if filesValue.Kind != bencode.KindList {
			return errors.New("torrent: files value is not a list")
		}

		torrent.Info.SingleFile = false

		for index, fileValue := range filesValue.List {

			file, err := parseTorrentFile(fileValue, index)

			if err != nil {
				return err
			}

			if file.Length > math.MaxInt64-total {
				return errors.New("torrent: total file length overflows int64")
			}

			file.Offset = total
			total += file.Length
			files = append(files, file)

		}

		if len(files) == 0 {
			return errors.New("torrent: files list is empty")
		}

	} else {

		lengthValue := infoValue.Get("length")

		if lengthValue == nil || lengthValue.Kind != bencode.KindInteger {
			return errors.New("torrent: missing or invalid length")
		}

		if lengthValue.Int < 0 {
			return errors.New("torrent: length must not be negative")
		}

		total = lengthValue.Int
		files = []TorrentFile{{
			Path:   []string{name},
			Length: total,
			Offset: 0,
		}}

	}

	torrent.Info.Length = total
	torrent.Info.Files = files

	pieceCount := 0

	if total > 0 {
		pieceCount = int((total + torrent.Info.PieceLength - 1) / torrent.Info.PieceLength)
	}

	if len(torrent.Info.Pieces)/sha1.Size != pieceCount {
		return fmt.Errorf(
			"torrent: expected %d pieces for %d bytes, got %d",
			pieceCount,
			total,
			len(torrent.Info.Pieces)/sha1.Size,
		)
	}

	return nil

}

func parseTorrentFile(value *bencode.Value, index int) (TorrentFile, error) {

	var result TorrentFile

	if value == nil || value.Kind != bencode.KindDictionary {
		return result, fmt.Errorf("torrent: file entry %d is not a dictionary", index)
	}

	lengthValue := value.Get("length")

	if lengthValue == nil || lengthValue.Kind != bencode.KindInteger {
		return result, fmt.Errorf("torrent: file entry %d has no valid length", index)
	}

	if lengthValue.Int < 0 {
		return result, fmt.Errorf("torrent: file entry %d has a negative length", index)
	}

	result.Length = lengthValue.Int
	result.Attr = optionalString(value.Get("attr"))

	if strings.Contains(result.Attr, "l") {
		return result, fmt.Errorf("torrent: file entry %d is a symlink", index)
	}

	if strings.Contains(result.Attr, "p") {
		result.Padding = true
	}

	pathValue := value.Get("path.utf-8")

	if pathValue == nil {
		pathValue = value.Get("path")
	}

	if pathValue == nil || pathValue.Kind != bencode.KindList {
		return result, fmt.Errorf("torrent: file entry %d has no valid path", index)
	}

	if len(pathValue.List) == 0 {
		return result, fmt.Errorf("torrent: file entry %d has an empty path", index)
	}

	for partIndex, partValue := range pathValue.List {

		if partValue == nil || partValue.Kind != bencode.KindString {
			return result, fmt.Errorf("torrent: file entry %d path part %d is not a string", index, partIndex)
		}

		part := string(partValue.Bytes)

		if err := ValidatePathComponent(part); err != nil {
			return result, fmt.Errorf("torrent: file entry %d path part %d: %w", index, partIndex, err)
		}

		result.Path = append(result.Path, part)

	}

	return result, nil

}

func parseAnnounceList(value *bencode.Value) ([][]string, error) {

	var result [][]string

	if value == nil {
		return result, nil
	}

	if value.Kind != bencode.KindList {
		return nil, errors.New("torrent: announce-list is not a list")
	}

	for tierIndex, tierValue := range value.List {

		if tierValue == nil {
			continue
		}

		if tierValue.Kind == bencode.KindString {

			tracker := string(tierValue.Bytes)

			if isTrackerURL(tracker) {
				result = append(result, []string{tracker})
			}

			continue

		}

		if tierValue.Kind != bencode.KindList {
			return nil, fmt.Errorf("torrent: announce-list tier %d is not a list", tierIndex)
		}

		tier := make([]string, 0)

		for _, trackerValue := range tierValue.List {

			if trackerValue == nil || trackerValue.Kind != bencode.KindString {
				continue
			}

			tracker := string(trackerValue.Bytes)

			if isTrackerURL(tracker) && !slices.Contains(tier, tracker) {
				tier = append(tier, tracker)
			}

		}

		if len(tier) > 0 {
			result = append(result, tier)
		}

	}

	return result, nil

}

func parseURLList(value *bencode.Value) ([]string, error) {

	var result []string

	if value == nil {
		return result, nil
	}

	add := func(webSeed string) {

		if isWebSeedURL(webSeed) && !slices.Contains(result, webSeed) {
			result = append(result, webSeed)
		}

	}

	switch value.Kind {

	case bencode.KindString:
		add(string(value.Bytes))

	case bencode.KindList:
		for _, entry := range value.List {
			if entry != nil && entry.Kind == bencode.KindString {
				add(string(entry.Bytes))
			}
		}

	default:
		return nil, errors.New("torrent: url-list is neither a string nor a list")

	}

	return result, nil

}

func optionalString(value *bencode.Value) string {

	if value == nil || value.Kind != bencode.KindString {
		return ""
	}

	return string(value.Bytes)

}

func (torrent *Torrent) TotalLength() int64 {

	if torrent == nil {
		return 0
	}

	return torrent.Info.Length

}

func (torrent *Torrent) PieceCount() int {

	if torrent == nil {
		return 0
	}

	return len(torrent.Info.Pieces) / sha1.Size

}

func (torrent *Torrent) PieceSize(index int) int64 {

	if torrent == nil || index < 0 || index >= torrent.PieceCount() {
		return 0
	}

	offset := int64(index) * torrent.Info.PieceLength
	remaining := torrent.TotalLength() - offset

	if remaining <= 0 {
		return 0
	}

	if remaining > torrent.Info.PieceLength {
		return torrent.Info.PieceLength
	}

	return remaining

}

func (torrent *Torrent) PieceHash(index int) ([20]byte, error) {

	var result [20]byte

	if index < 0 || index >= torrent.PieceCount() {
		return result, fmt.Errorf("torrent: piece index %d out of range", index)
	}

	copy(result[:], torrent.Info.Pieces[index*sha1.Size:(index+1)*sha1.Size])

	return result, nil

}

func (torrent *Torrent) Trackers() []string {

	var result []string

	add := func(tracker string) {

		if isTrackerURL(tracker) && !slices.Contains(result, tracker) {
			result = append(result, tracker)
		}

	}

	add(torrent.Announce)

	for _, tier := range torrent.AnnounceList {
		for _, tracker := range tier {
			add(tracker)
		}
	}

	return result

}

func (torrent *Torrent) RelativePath(file TorrentFile) []string {

	if torrent.Info.SingleFile {
		return append([]string{}, file.Path...)
	}

	result := make([]string, 0, len(file.Path)+1)
	result = append(result, torrent.Info.Name)
	result = append(result, file.Path...)

	return result

}

func BuildTorrentFile(infoRaw []byte, trackers []string, webSeeds []string) ([]byte, error) {

	if len(infoRaw) == 0 {
		return nil, errors.New("torrent: cannot build a torrent without info bytes")
	}

	infoValue, err := bencode.Decode(infoRaw)

	if err != nil {
		return nil, fmt.Errorf("torrent: invalid info dictionary: %w", err)
	}

	if infoValue.Kind != bencode.KindDictionary {
		return nil, errors.New("torrent: info bytes are not a dictionary")
	}

	root := bencode.NewDict()

	cleanTrackers := make([]string, 0)

	for _, tracker := range trackers {

		if isTrackerURL(tracker) && !slices.Contains(cleanTrackers, tracker) {
			cleanTrackers = append(cleanTrackers, tracker)
		}

	}

	if len(cleanTrackers) > 0 {

		root.Set("announce", bencode.NewString(cleanTrackers[0]))

		tiers := make([]*bencode.Value, 0, len(cleanTrackers))

		for _, tracker := range cleanTrackers {
			tiers = append(tiers, bencode.NewList(bencode.NewString(tracker)))
		}

		root.Set("announce-list", bencode.NewList(tiers...))

	}

	cleanWebSeeds := make([]string, 0)

	for _, webSeed := range webSeeds {

		if isWebSeedURL(webSeed) && !slices.Contains(cleanWebSeeds, webSeed) {
			cleanWebSeeds = append(cleanWebSeeds, webSeed)
		}

	}

	if len(cleanWebSeeds) == 1 {

		root.Set("url-list", bencode.NewString(cleanWebSeeds[0]))

	} else if len(cleanWebSeeds) > 1 {

		values := make([]*bencode.Value, 0, len(cleanWebSeeds))

		for _, webSeed := range cleanWebSeeds {
			values = append(values, bencode.NewString(webSeed))
		}

		root.Set("url-list", bencode.NewList(values...))

	}

	root.Set("info", infoValue)

	return root.Encode()

}

func SafeFilename(value string) string {

	value = strings.TrimSpace(value)

	if value == "" {
		return ""
	}

	var result strings.Builder

	for _, character := range value {

		if character == '/' || character == '\\' || character == 0 {
			result.WriteRune('_')
		} else if character < 0x20 || character == 0x7f {
			result.WriteRune('_')
		} else {
			result.WriteRune(character)
		}

	}

	resultValue := strings.Trim(result.String(), " .")

	if resultValue == "" {
		return ""
	}

	return resultValue

}

func ValidatePathComponent(value string) error {

	if value == "" {
		return errors.New("empty path component")
	}

	if value == "." || value == ".." {
		return errors.New("relative path component")
	}

	if strings.ContainsAny(value, "/\\\x00") {
		return errors.New("path component contains a separator or NUL byte")
	}

	for _, character := range value {

		if character < 0x20 || character == 0x7f {
			return errors.New("path component contains a control character")
		}

	}

	return nil

}
