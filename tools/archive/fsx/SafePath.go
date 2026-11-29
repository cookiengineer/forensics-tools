package fsx

import "errors"
import "fmt"
import "os"
import "path"
import "path/filepath"
import "strings"

// SafeJoin joins an archive entry name to root and rejects paths that would
// escape the destination directory.
func SafeJoin(root string, name string) (string, error) {

	if strings.ContainsRune(name, 0) {
		return "", errors.New("archive entry contains a NUL byte")
	}

	normalized := strings.ReplaceAll(name, "\\", "/")
	normalized = strings.TrimPrefix(normalized, "./")
	cleaned := path.Clean(normalized)

	if cleaned == "" || cleaned == "." {
		return "", errors.New("archive entry has an empty name")
	}

	if strings.HasPrefix(cleaned, "/") || cleaned == ".." || strings.HasPrefix(cleaned, "../") {
		return "", fmt.Errorf("archive entry escapes the destination: %q", name)
	}

	if len(cleaned) >= 2 && cleaned[1] == ':' {
		return "", fmt.Errorf("archive entry contains a drive prefix: %q", name)
	}

	target := filepath.Join(root, filepath.FromSlash(cleaned))
	relative, err := filepath.Rel(root, target)

	if err != nil {
		return "", err
	}

	if relative == ".." || strings.HasPrefix(relative, ".."+string(filepath.Separator)) {
		return "", fmt.Errorf("archive entry escapes the destination: %q", name)
	}

	return target, nil

}

// EnsureNoSymlinkParents verifies that no parent component of target beneath
// root is a symbolic link. This prevents archives from writing through a link.
func EnsureNoSymlinkParents(root string, target string) error {

	absolute_root, err := filepath.Abs(root)

	if err != nil {
		return err
	}

	absolute_target, err := filepath.Abs(target)

	if err != nil {
		return err
	}

	relative, err := filepath.Rel(absolute_root, absolute_target)

	if err != nil {
		return err
	}

	if relative == ".." || strings.HasPrefix(relative, ".."+string(filepath.Separator)) {
		return errors.New("target escapes extraction root")
	}

	parts := strings.Split(relative, string(filepath.Separator))
	current := absolute_root

	for index := 0; index < len(parts)-1; index++ {

		current = filepath.Join(current, parts[index])

		info, err := os.Lstat(current)

		if err != nil {

			if os.IsNotExist(err) {
				continue
			}

			return err

		}

		if info.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("refusing to write through symbolic link %q", current)
		}

	}

	return nil

}
