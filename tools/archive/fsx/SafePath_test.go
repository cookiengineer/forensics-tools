package fsx

import "os"
import "path/filepath"
import "testing"

func TestSafeJoin(t *testing.T) {

	root := t.TempDir()

	invalid := []string{
		"../evil",
		"a/../../evil",
		"/etc/passwd",
		"C:/Windows/system.ini",
		"",
		".",
	}

	for _, name := range invalid {

		if _, err := SafeJoin(root, name); err == nil {
			t.Fatalf("SafeJoin(%q) did not reject the path", name)
		}

	}

	valid := []string{
		"file.txt",
		"a/b/c.txt",
		"./a/b.txt",
		"a\\b.txt",
	}

	for _, name := range valid {

		target, err := SafeJoin(root, name)

		if err != nil {
			t.Fatalf("SafeJoin(%q) failed: %v", name, err)
		}

		relative, err := filepath.Rel(root, target)

		if err != nil {
			t.Fatalf("Rel(%q) failed: %v", target, err)
		}

		if relative == ".." || filepath.IsAbs(relative) {
			t.Fatalf("SafeJoin(%q) escaped root: %q", name, relative)
		}

	}

}

func TestEnsureNoSymlinkParents(t *testing.T) {

	root := t.TempDir()
	target_directory := filepath.Join(root, "target")
	link := filepath.Join(root, "link")

	err := os.MkdirAll(target_directory, 0o755)

	if err != nil {
		t.Fatal(err)
	}

	err = os.Symlink(target_directory, link)

	if err != nil {
		t.Fatal(err)
	}

	target := filepath.Join(link, "file.txt")

	if err := EnsureNoSymlinkParents(root, target); err == nil {
		t.Fatal("EnsureNoSymlinkParents did not reject a symlink parent")
	}

}
