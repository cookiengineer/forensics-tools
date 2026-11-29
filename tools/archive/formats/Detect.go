package formats

import "errors"
import "io"
import "os"
import "path/filepath"
import "strings"

type suffixEntry struct {
	Suffix string
	Info   Info
}

var suffixTable = []suffixEntry{
	{".tar.gz", Info{Kind: Tar, Compression: GzipCompression, Container: true, Writable: true}},
	{".tar.bz2", Info{Kind: Tar, Compression: Bzip2Compression, Container: true, Writable: true}},
	{".tar.xz", Info{Kind: Tar, Compression: XzCompression, Container: true, Writable: true}},
	{".tar.zst", Info{Kind: Tar, Compression: ZstdCompression, Container: true, Writable: true}},
	{".tar.z", Info{Kind: Tar, Compression: CompressCompression, Container: true, Writable: true}},
	{".tgz", Info{Kind: Tar, Compression: GzipCompression, Container: true, Writable: true}},
	{".tbz2", Info{Kind: Tar, Compression: Bzip2Compression, Container: true, Writable: true}},
	{".tbz", Info{Kind: Tar, Compression: Bzip2Compression, Container: true, Writable: true}},
	{".txz", Info{Kind: Tar, Compression: XzCompression, Container: true, Writable: true}},
	{".tzst", Info{Kind: Tar, Compression: ZstdCompression, Container: true, Writable: true}},
	{".tar", Info{Kind: Tar, Container: true, Writable: true}},
	{".zip", Info{Kind: Zip, Container: true, Writable: true}},
	{".crx", Info{Kind: Crx, Container: true, ReadOnly: true}},
	{".deb", Info{Kind: Deb, Container: true, ReadOnly: true}},
	{".7z", Info{Kind: SevenZip, Container: true, External: true}},
	{".rar", Info{Kind: Rar, Container: true, External: true}},
	{".gz", Info{Kind: Gzip, Compression: GzipCompression, ReadOnly: true}},
	{".bz2", Info{Kind: Bzip2, Compression: Bzip2Compression, ReadOnly: true}},
	{".xz", Info{Kind: Xz, Compression: XzCompression, ReadOnly: true}},
	{".zst", Info{Kind: Zstd, Compression: ZstdCompression, ReadOnly: true}},
	{".z", Info{Kind: Compress, Compression: CompressCompression, Writable: true}},
}

// DetectSuffix returns format information based on the longest matching suffix.
func DetectSuffix(name string) (Info, bool) {

	lower := strings.ToLower(name)

	for _, entry := range suffixTable {

		if strings.HasSuffix(lower, entry.Suffix) {

			info := entry.Info
			info.Suffix = entry.Suffix

			return info, true

		}

	}

	return Info{}, false

}

// Stem removes the detected archive suffix from a filename.
func Stem(name string) string {

	lower := strings.ToLower(name)

	for _, entry := range suffixTable {

		if strings.HasSuffix(lower, entry.Suffix) {
			return name[0 : len(name)-len(entry.Suffix)]
		}

	}

	extension := filepath.Ext(name)

	if extension != "" {
		return name[0 : len(name)-len(extension)]
	}

	return name

}

func magicInfo(header []byte) (Info, bool) {

	if len(header) >= 4 && string(header[0:4]) == "Cr24" {
		return Info{Kind: Crx, Container: true, ReadOnly: true}, true
	}

	if len(header) >= 8 && string(header[0:8]) == "!<arch>\n" {
		return Info{Kind: Deb, Container: true, ReadOnly: true}, true
	}

	if len(header) >= 4 && header[0] == 'P' && header[1] == 'K' {

		if header[2] == 0x03 && header[3] == 0x04 {
			return Info{Kind: Zip, Container: true, Writable: true}, true
		}

		if header[2] == 0x05 && header[3] == 0x06 {
			return Info{Kind: Zip, Container: true, Writable: true}, true
		}

		if header[2] == 0x07 && header[3] == 0x08 {
			return Info{Kind: Zip, Container: true, Writable: true}, true
		}

	}

	if len(header) >= 2 && header[0] == 0x1f && header[1] == 0x8b {
		return Info{Kind: Gzip, Compression: GzipCompression, ReadOnly: true}, true
	}

	if len(header) >= 3 && header[0] == 'B' && header[1] == 'Z' && header[2] == 'h' {
		return Info{Kind: Bzip2, Compression: Bzip2Compression, ReadOnly: true}, true
	}

	if len(header) >= 6 && header[0] == 0xfd && header[1] == 0x37 && header[2] == 0x7a && header[3] == 0x58 && header[4] == 0x5a && header[5] == 0x00 {
		return Info{Kind: Xz, Compression: XzCompression, ReadOnly: true}, true
	}

	if len(header) >= 4 && header[0] == 0x28 && header[1] == 0xb5 && header[2] == 0x2f && header[3] == 0xfd {
		return Info{Kind: Zstd, Compression: ZstdCompression, ReadOnly: true}, true
	}

	if len(header) >= 6 && header[0] == 0x37 && header[1] == 0x7a && header[2] == 0xbc && header[3] == 0xaf && header[4] == 0x27 && header[5] == 0x1c {
		return Info{Kind: SevenZip, Container: true, ReadOnly: true}, true
	}

	if len(header) >= 7 && string(header[0:6]) == "Rar!\x1a\x07" {
		return Info{Kind: Rar, Container: true, ReadOnly: true}, true
	}

	if len(header) >= 2 && header[0] == 0x1f && header[1] == 0x9d {
		return Info{Kind: Compress, Compression: CompressCompression, ReadOnly: true}, true
	}

	if len(header) >= 262 && string(header[257:262]) == "ustar" {
		return Info{Kind: Tar, Container: true, Writable: true}, true
	}

	return Info{}, false

}

// DetectFile detects an archive format from the filename, with magic-byte
// fallback for files that have an unknown or missing extension.
func DetectFile(path string) (Info, error) {

	name := filepath.Base(path)

	if info, ok := DetectSuffix(name); ok {
		return info, nil
	}

	file, err := os.Open(path)

	if err != nil {
		return Info{}, err
	}

	defer file.Close()

	header := make([]byte, 1024)
	n, err := file.Read(header)

	if err != nil && err != io.EOF && n == 0 {
		return Info{}, err
	}

	if info, ok := magicInfo(header[0:n]); ok {

		extension := filepath.Ext(name)
		info.Suffix = strings.ToLower(extension)

		return info, nil

	}

	return Info{}, errors.New("unsupported archive format for \"" + name + "\"")

}

// DetectMagic detects a format from raw header bytes.
func DetectMagic(header []byte) (Info, bool) {

	return magicInfo(header)

}

// SupportedSuffixes returns all known suffixes for usage messages.
func SupportedSuffixes() []string {

	result := make([]string, 0, len(suffixTable))

	for _, entry := range suffixTable {
		result = append(result, entry.Suffix)
	}

	return result

}

// WritableSuffixes returns all suffixes that can be created by archive-pack.
func WritableSuffixes() []string {

	result := make([]string, 0)

	for _, entry := range suffixTable {

		if entry.Info.Writable || entry.Info.External {
			result = append(result, entry.Suffix)
		}

	}

	return result

}

// IsTarPayload checks whether the first bytes of a decompressed stream look
// like a tar archive.
func IsTarPayload(header []byte) bool {

	if len(header) >= 262 && string(header[257:262]) == "ustar" {
		return true
	}

	return false

}
