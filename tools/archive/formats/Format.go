package formats

type Kind int

const (
	Unknown Kind = iota
	Tar
	Zip
	Crx
	Deb
	SevenZip
	Rar
	Gzip
	Bzip2
	Xz
	Zstd
	Compress
)

type Compression int

const (
	None Compression = iota
	GzipCompression
	Bzip2Compression
	XzCompression
	ZstdCompression
	CompressCompression
)

// Info describes a detected archive or compression format.
type Info struct {
	Kind        Kind
	Compression Compression
	Suffix      string
	Container   bool
	Writable    bool
	External    bool
	ReadOnly    bool
}

func (info Info) Name() string {

	switch info.Kind {
	case Tar:
		return "tar"
	case Zip:
		return "zip"
	case Crx:
		return "crx"
	case Deb:
		return "deb"
	case SevenZip:
		return "7z"
	case Rar:
		return "rar"
	case Gzip:
		return "gzip"
	case Bzip2:
		return "bzip2"
	case Xz:
		return "xz"
	case Zstd:
		return "zstd"
	case Compress:
		return "compress"
	default:
		return "unknown"
	}

}

func (info Info) IsRawCompression() bool {

	return info.Kind == Gzip || info.Kind == Bzip2 || info.Kind == Xz || info.Kind == Zstd || info.Kind == Compress

}
