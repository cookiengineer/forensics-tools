package formats

import "testing"

func TestDetectSuffix(t *testing.T) {

	tests := map[string]Kind{
		"foo.tar.gz":  Tar,
		"foo.tgz":     Tar,
		"foo.tar.bz2": Tar,
		"foo.tbz2":    Tar,
		"foo.tar.xz":  Tar,
		"foo.txz":     Tar,
		"foo.tar.zst": Tar,
		"foo.tzst":    Tar,
		"foo.tar.Z":   Tar,
		"foo.tar":     Tar,
		"foo.zip":     Zip,
		"foo.crx":     Crx,
		"foo.deb":     Deb,
		"foo.7z":      SevenZip,
		"foo.rar":     Rar,
		"foo.gz":      Gzip,
		"foo.bz2":     Bzip2,
		"foo.xz":      Xz,
		"foo.zst":     Zstd,
		"foo.Z":       Compress,
	}

	for name, expected := range tests {

		info, ok := DetectSuffix(name)

		if !ok {
			t.Fatalf("DetectSuffix(%q) did not detect a format", name)
		}

		if info.Kind != expected {
			t.Fatalf("DetectSuffix(%q) = %v, want %v", name, info.Kind, expected)
		}

	}

}

func TestStem(t *testing.T) {

	tests := map[string]string{
		"foo.tar.gz":  "foo",
		"foo.tgz":     "foo",
		"foo.tar.bz2": "foo",
		"foo.tar.xz":  "foo",
		"foo.tar.zst": "foo",
		"foo.tar.Z":   "foo",
		"foo.tar":     "foo",
		"foo.zip":     "foo",
		"foo.crx":     "foo",
		"foo.deb":     "foo",
		"foo.7z":      "foo",
		"foo.rar":     "foo",
		"foo.gz":      "foo",
		"foo.txt.gz":  "foo.txt",
		"foo.Z":       "foo",
	}

	for name, expected := range tests {

		if result := Stem(name); result != expected {
			t.Fatalf("Stem(%q) = %q, want %q", name, result, expected)
		}

	}

}

func TestDetectMagic(t *testing.T) {

	tests := map[string][]byte{
		"zip":  []byte("PK\x03\x04"),
		"crx":  []byte("Cr24"),
		"deb":  []byte("!<arch>\n"),
		"gzip": {0x1f, 0x8b},
		"bz2":  []byte("BZh"),
		"xz":   {0xfd, '7', 'z', 'X', 'Z', 0x00},
		"zst":  {0x28, 0xb5, 0x2f, 0xfd},
		"7z":   {'7', 'z', 0xbc, 0xaf, 0x27, 0x1c},
	}

	for name, header := range tests {

		if _, ok := DetectMagic(header); !ok {
			t.Fatalf("DetectMagic(%s) did not detect a format", name)
		}

	}

}
