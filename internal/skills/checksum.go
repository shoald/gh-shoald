package skills

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io/fs"
	"os"
)

func skillChecksum(root *os.Root, dir string) (string, error) {
	info, err := root.Lstat(dir)
	if err != nil {
		return "", fmt.Errorf("inspecting skill directory: %w", err)
	}

	if !info.IsDir() {
		return "", fmt.Errorf("expected a directory at %q", dir)
	}

	skill, err := root.OpenRoot(dir)
	if err != nil {
		return "", fmt.Errorf("opening skill directory: %w", err)
	}
	defer skill.Close()

	h := sha256.New()
	fsys := skill.FS()

	err = fs.WalkDir(fsys, ".", func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}

		if d.IsDir() {
			return nil
		}

		if !d.Type().IsRegular() {
			return fmt.Errorf("unsupported file type at %q", path)
		}

		data, err := fs.ReadFile(fsys, path)
		if err != nil {
			return fmt.Errorf("reading %q: %w", path, err)
		}

		sum := sha256.Sum256(data)

		h.Write([]byte(path))
		h.Write([]byte{0})
		h.Write(sum[:])

		return nil
	})
	if err != nil {
		return "", fmt.Errorf("calculating checksum for %q: %w", dir, err)
	}

	return hex.EncodeToString(h.Sum(nil)), nil
}
