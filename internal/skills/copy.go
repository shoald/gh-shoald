package skills

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
)

func copyFile(src, dst *os.Root, path string) error {
	in, err := src.Open(path)
	if err != nil {
		return fmt.Errorf("opening source file %q: %w", path, err)
	}
	defer in.Close()

	info, err := in.Stat()
	if err != nil {
		return fmt.Errorf("inspecting source file %q: %w", path, err)
	}

	if !info.Mode().IsRegular() {
		return fmt.Errorf("unsupported file type at %q", path)
	}

	mode := os.FileMode(0o600)

	if info.Mode()&0o111 != 0 {
		mode = 0o700
	}

	flags := os.O_WRONLY | os.O_CREATE | os.O_EXCL

	out, err := dst.OpenFile(path, flags, mode)
	if err != nil {
		return fmt.Errorf("creating destination file %q: %w", path, err)
	}

	if _, err := io.Copy(out, in); err != nil {
		_ = out.Close()
		return fmt.Errorf("copying file %q: %w", path, err)
	}

	if err := out.Close(); err != nil {
		return fmt.Errorf("closing destination file %q: %w", path, err)
	}

	return nil
}

func copyDirectory(src, dst *os.Root) error {
	return fs.WalkDir(
		src.FS(),
		".",
		func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				return fmt.Errorf("walking %q: %w", path, err)
			}

			if path == "." {
				return nil
			}

			local, err := filepath.Localize(path)
			if err != nil {
				return fmt.Errorf("invalid path %q: %w", path, err)
			}

			if d.IsDir() {
				if err := dst.Mkdir(local, 0o750); err != nil {
					return fmt.Errorf(
						"creating directory %q: %w",
						local,
						err,
					)
				}

				return nil
			}

			if !d.Type().IsRegular() {
				return fmt.Errorf("unsupported file type at %q", path)
			}

			return copyFile(src, dst, local)
		},
	)
}

func copySkill(stage, target *os.Root, name string) (err error) {
	if !filepath.IsLocal(name) ||
		filepath.Base(name) != name ||
		name == "." {
		return fmt.Errorf("invalid skill name %q", name)
	}

	info, err := stage.Lstat(name)
	if err != nil {
		return fmt.Errorf("inspecting staged skill %q: %w", name, err)
	}

	if !info.IsDir() {
		return fmt.Errorf("expected a directory at %q", name)
	}

	src, err := stage.OpenRoot(name)
	if err != nil {
		return fmt.Errorf("opening staged skill %q: %w", name, err)
	}
	defer src.Close()

	if err := target.Mkdir(name, 0o750); err != nil {
		return fmt.Errorf("creating skill directory %q: %w", name, err)
	}

	defer func() {
		if err == nil {
			return
		}

		if removeErr := target.RemoveAll(name); removeErr != nil {
			err = errors.Join(err, fmt.Errorf(
				"removing incomplete skill %q: %w",
				name,
				removeErr,
			))
		}
	}()

	dst, err := target.OpenRoot(name)
	if err != nil {
		return fmt.Errorf("opening skill directory %q: %w", name, err)
	}
	defer dst.Close()

	if err := copyDirectory(src, dst); err != nil {
		return fmt.Errorf("copying skill %q: %w", name, err)
	}

	return nil
}
