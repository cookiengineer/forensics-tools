package archiver

import "archive/tar"
import "archive/zip"
import "compress/gzip"
import "io"
import "os"
import "os/exec"
import "path/filepath"
import "testing"

func createTree(t *testing.T, base string) string {

	t.Helper()

	root := filepath.Join(base, "case")

	err := os.MkdirAll(filepath.Join(root, "sub"), 0o755)

	if err != nil {
		t.Fatal(err)
	}

	err = os.MkdirAll(filepath.Join(root, "empty"), 0o755)

	if err != nil {
		t.Fatal(err)
	}

	err = os.WriteFile(filepath.Join(root, "a.txt"), []byte("hello\n"), 0o644)

	if err != nil {
		t.Fatal(err)
	}

	err = os.WriteFile(filepath.Join(root, "sub", "b.txt"), []byte("world\n"), 0o644)

	if err != nil {
		t.Fatal(err)
	}

	err = os.WriteFile(filepath.Join(base, "outside.txt"), []byte("outside\n"), 0o644)

	if err != nil {
		t.Fatal(err)
	}

	err = os.Symlink("sub/b.txt", filepath.Join(root, "link"))

	if err != nil {
		t.Fatal(err)
	}

	err = os.Symlink("../outside.txt", filepath.Join(root, "escape"))

	if err != nil {
		t.Fatal(err)
	}

	return root

}

func checkTree(t *testing.T, root string) {

	t.Helper()

	content, err := os.ReadFile(filepath.Join(root, "a.txt"))

	if err != nil {
		t.Fatal(err)
	}

	if string(content) != "hello\n" {
		t.Fatalf("unexpected a.txt content: %q", string(content))
	}

	content, err = os.ReadFile(filepath.Join(root, "sub", "b.txt"))

	if err != nil {
		t.Fatal(err)
	}

	if string(content) != "world\n" {
		t.Fatalf("unexpected b.txt content: %q", string(content))
	}

	info, err := os.Stat(filepath.Join(root, "empty"))

	if err != nil {
		t.Fatal(err)
	}

	if !info.IsDir() {
		t.Fatal("empty directory was not restored")
	}

	info, err = os.Lstat(filepath.Join(root, "link"))

	if err != nil {
		t.Fatal(err)
	}

	if info.Mode()&os.ModeSymlink == 0 {
		t.Fatal("link is not a symbolic link")
	}

	target, err := os.Readlink(filepath.Join(root, "link"))

	if err != nil {
		t.Fatal(err)
	}

	if target != "sub/b.txt" {
		t.Fatalf("unexpected link target: %q", target)
	}

	info, err = os.Lstat(filepath.Join(root, "escape"))

	if err != nil {
		t.Fatal(err)
	}

	if info.Mode()&os.ModeSymlink == 0 {
		t.Fatal("escape was followed instead of preserved as a symlink")
	}

	target, err = os.Readlink(filepath.Join(root, "escape"))

	if err != nil {
		t.Fatal(err)
	}

	if target != "../outside.txt" {
		t.Fatalf("unexpected escape target: %q", target)
	}

}

func TestRoundTrip(t *testing.T) {

	suffixes := []string{
		".tar",
		".tar.gz",
		".tgz",
		".tar.bz2",
		".tbz2",
		".tar.xz",
		".txz",
		".tar.zst",
		".tzst",
		".tar.Z",
		".zip",
	}

	for _, suffix := range suffixes {

		t.Run(suffix, func(t *testing.T) {

			base := t.TempDir()
			source := createTree(t, base)
			archive := filepath.Join(base, "case"+suffix)
			destination := filepath.Join(base, "restored")

			_, _, err := Pack(source, Options{Output: archive})

			if err != nil {
				t.Fatal(err)
			}

			_, _, err = Unpack(archive, Options{Output: destination})

			if err != nil {
				t.Fatal(err)
			}

			checkTree(t, destination)

		})

	}

}

func TestRawGzip(t *testing.T) {

	base := t.TempDir()
	input := filepath.Join(base, "data.txt.gz")
	output := filepath.Join(base, "restored.txt")

	file, err := os.Create(input)

	if err != nil {
		t.Fatal(err)
	}

	writer := gzip.NewWriter(file)
	_, err = writer.Write([]byte("raw payload\n"))

	if err != nil {
		t.Fatal(err)
	}

	err = writer.Close()

	if err != nil {
		t.Fatal(err)
	}

	err = file.Close()

	if err != nil {
		t.Fatal(err)
	}

	_, _, err = Unpack(input, Options{Output: output})

	if err != nil {
		t.Fatal(err)
	}

	content, err := os.ReadFile(output)

	if err != nil {
		t.Fatal(err)
	}

	if string(content) != "raw payload\n" {
		t.Fatalf("unexpected output: %q", string(content))
	}

}

func TestSingleFileCompress(t *testing.T) {

	base := t.TempDir()
	input := filepath.Join(base, "data.txt")
	archive := filepath.Join(base, "data.txt.Z")
	output := filepath.Join(base, "restored.txt")

	err := os.WriteFile(input, []byte("raw .Z payload\n"), 0o644)

	if err != nil {
		t.Fatal(err)
	}

	_, stats, err := Pack(input, Options{Output: archive})

	if err != nil {
		t.Fatal(err)
	}

	if stats.Files != 1 {
		t.Fatalf("expected 1 packed file, got %d", stats.Files)
	}

	_, _, err = Unpack(archive, Options{Output: output})

	if err != nil {
		t.Fatal(err)
	}

	content, err := os.ReadFile(output)

	if err != nil {
		t.Fatal(err)
	}

	if string(content) != "raw .Z payload\n" {
		t.Fatalf("unexpected output: %q", string(content))
	}

}

func TestZipSlip(t *testing.T) {

	base := t.TempDir()
	archive := filepath.Join(base, "slip.zip")
	destination := filepath.Join(base, "restored")

	file, err := os.Create(archive)

	if err != nil {
		t.Fatal(err)
	}

	writer := zip.NewWriter(file)
	entry, err := writer.Create("../evil.txt")

	if err != nil {
		t.Fatal(err)
	}

	_, err = entry.Write([]byte("pwned"))

	if err != nil {
		t.Fatal(err)
	}

	err = writer.Close()

	if err != nil {
		t.Fatal(err)
	}

	err = file.Close()

	if err != nil {
		t.Fatal(err)
	}

	_, _, err = Unpack(archive, Options{Output: destination})

	if err == nil {
		t.Fatal("Unpack did not reject a path traversal entry")
	}

	if _, err := os.Stat(filepath.Join(base, "evil.txt")); err == nil {
		t.Fatal("Unpack wrote outside the destination")
	}

}

func TestZipSymlinkParentEscape(t *testing.T) {

	base := t.TempDir()
	archive := filepath.Join(base, "links.zip")
	destination := filepath.Join(base, "restored")
	outside := filepath.Join(base, "outside")

	err := os.MkdirAll(outside, 0o755)

	if err != nil {
		t.Fatal(err)
	}

	file, err := os.Create(archive)

	if err != nil {
		t.Fatal(err)
	}

	writer := zip.NewWriter(file)

	header := &zip.FileHeader{Name: "dir", Method: zip.Store}
	header.SetMode(os.ModeSymlink | 0o777)

	entry, err := writer.CreateHeader(header)

	if err != nil {
		t.Fatal(err)
	}

	_, err = entry.Write([]byte(outside))

	if err != nil {
		t.Fatal(err)
	}

	entry, err = writer.Create("dir/pwn.txt")

	if err != nil {
		t.Fatal(err)
	}

	_, err = entry.Write([]byte("pwned"))

	if err != nil {
		t.Fatal(err)
	}

	err = writer.Close()

	if err != nil {
		t.Fatal(err)
	}

	err = file.Close()

	if err != nil {
		t.Fatal(err)
	}

	_, _, err = Unpack(archive, Options{Output: destination})

	if err == nil {
		t.Fatal("Unpack did not reject writing through a symbolic link")
	}

	if _, err := os.Stat(filepath.Join(outside, "pwn.txt")); err == nil {
		t.Fatal("Unpack wrote through a symbolic link")
	}

}

func TestForceReplace(t *testing.T) {

	base := t.TempDir()
	source := createTree(t, base)
	archive := filepath.Join(base, "case.tar.gz")
	destination := filepath.Join(base, "restored")

	_, _, err := Pack(source, Options{Output: archive})

	if err != nil {
		t.Fatal(err)
	}

	err = os.MkdirAll(destination, 0o755)

	if err != nil {
		t.Fatal(err)
	}

	err = os.WriteFile(filepath.Join(destination, "old.txt"), []byte("old\n"), 0o644)

	if err != nil {
		t.Fatal(err)
	}

	_, _, err = Unpack(archive, Options{Output: destination})

	if err == nil {
		t.Fatal("Unpack did not reject an existing destination")
	}

	_, _, err = Unpack(archive, Options{Output: destination, Force: true})

	if err != nil {
		t.Fatal(err)
	}

	if _, err := os.Stat(filepath.Join(destination, "old.txt")); err == nil {
		t.Fatal("forced extraction kept the old destination content")
	}

	checkTree(t, destination)

}

func TestPackExcludesOutputInsideInput(t *testing.T) {

	base := t.TempDir()
	source := createTree(t, base)
	archive := filepath.Join(source, "self.tar.gz")

	_, _, err := Pack(source, Options{Output: archive})

	if err != nil {
		t.Fatal(err)
	}

	file, err := os.Open(archive)

	if err != nil {
		t.Fatal(err)
	}

	defer file.Close()

	reader, err := gzip.NewReader(file)

	if err != nil {
		t.Fatal(err)
	}

	defer reader.Close()

	tar_reader := tar.NewReader(reader)

	for {

		header, err := tar_reader.Next()

		if err == io.EOF {
			break
		}

		if err != nil {
			t.Fatal(err)
		}

		if header.Name == "case/self.tar.gz" {
			t.Fatal("archive contains its own output file")
		}

	}

}

func TestUnpackDoesNotOverwriteInput(t *testing.T) {

	base := t.TempDir()
	input := filepath.Join(base, "data.gz")

	file, err := os.Create(input)

	if err != nil {
		t.Fatal(err)
	}

	writer := gzip.NewWriter(file)
	_, err = writer.Write([]byte("test\n"))

	if err != nil {
		t.Fatal(err)
	}

	err = writer.Close()

	if err != nil {
		t.Fatal(err)
	}

	err = file.Close()

	if err != nil {
		t.Fatal(err)
	}

	_, _, err = Unpack(input, Options{Output: input})

	if err == nil {
		t.Fatal("Unpack did not reject overwriting the input file")
	}

}

func TestPackSymlinkDoesNotFollow(t *testing.T) {

	base := t.TempDir()
	source := createTree(t, base)
	archive := filepath.Join(base, "case.tar.gz")

	_, stats, err := Pack(source, Options{Output: archive})

	if err != nil {
		t.Fatal(err)
	}

	if stats.Symlinks != 2 {
		t.Fatalf("expected 2 symbolic links, got %d", stats.Symlinks)
	}

}

func TestExternalSevenZipWrite(t *testing.T) {

	if _, err := exec.LookPath("7z"); err != nil {
		if _, err := exec.LookPath("7zz"); err != nil {
			t.Skip("neither 7z nor 7zz is installed")
		}
	}

	base := t.TempDir()
	source := createTree(t, base)
	archive := filepath.Join(base, "case.7z")
	destination := filepath.Join(base, "restored")

	_, _, err := Pack(source, Options{Output: archive})

	if err != nil {
		t.Fatal(err)
	}

	_, _, err = Unpack(archive, Options{Output: destination})

	if err != nil {
		t.Fatal(err)
	}

	checkTree(t, destination)

}

func TestExternalRarWrite(t *testing.T) {

	if _, err := exec.LookPath("rar"); err != nil {
		if _, err := exec.LookPath("rar5"); err != nil {
			t.Skip("neither rar nor rar5 is installed")
		}
	}

	base := t.TempDir()
	source := createTree(t, base)
	archive := filepath.Join(base, "case.rar")
	destination := filepath.Join(base, "restored")

	_, _, err := Pack(source, Options{Output: archive})

	if err != nil {
		t.Fatal(err)
	}

	_, _, err = Unpack(archive, Options{Output: destination})

	if err != nil {
		t.Fatal(err)
	}

	checkTree(t, destination)

}

func TestExternalFallbackCanBeDisabled(t *testing.T) {

	base := t.TempDir()
	source := createTree(t, base)
	archive := filepath.Join(base, "case.7z")

	_, _, err := Pack(source, Options{Output: archive, NoExternal: true})

	if err == nil {
		t.Fatal("Pack used external fallback despite NoExternal")
	}

	if _, err := os.Stat(archive); err == nil {
		t.Fatal("Pack created an archive despite disabled fallback")
	}

}

func TestExternalFallbackRequiresProgram(t *testing.T) {

	t.Setenv("PATH", "")

	base := t.TempDir()
	source := createTree(t, base)
	archive := filepath.Join(base, "case.7z")

	_, _, err := Pack(source, Options{Output: archive})

	if err == nil {
		t.Fatal("Pack succeeded without an external 7z program")
	}

}
