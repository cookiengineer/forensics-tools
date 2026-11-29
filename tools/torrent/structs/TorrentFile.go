package structs

type TorrentFile struct {
	Path    []string
	Length  int64
	Offset  int64
	Padding bool
	Attr    string
}
