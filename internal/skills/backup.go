package skills

import (
	"crypto/rand"
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

type skillBackup struct {
	target   *os.Root
	name     string
	dir      string
	checksum string
}

func (b *skillBackup) path() string {
	return filepath.Join(b.dir, b.name)
}

func backupSkill(
	target *os.Root,
	name, checksum string,
) (*skillBackup, error) {
	if !filepath.IsLocal(name) ||
		filepath.Base(name) != name ||
		name == "." {
		return nil, fmt.Errorf("invalid skill name %q", name)
	}

	current, err := skillChecksum(target, name)
	if err != nil {
		return nil, fmt.Errorf(
			"checking skill %q before backup: %w",
			name,
			err,
		)
	}

	if current != checksum {
		return nil, fmt.Errorf(
			"skill %q has been modified",
			name,
		)
	}

	backup := &skillBackup{
		target:   target,
		name:     name,
		dir:      ".shoald-backup-" + rand.Text(),
		checksum: checksum,
	}

	if err := target.Mkdir(backup.dir, 0o700); err != nil {
		return nil, fmt.Errorf(
			"creating backup directory: %w",
			err,
		)
	}

	if err := target.Rename(name, backup.path()); err != nil {
		renameErr := fmt.Errorf(
			"backing up skill %q: %w",
			name,
			err,
		)

		if removeErr := target.Remove(backup.dir); removeErr != nil {
			return nil, errors.Join(renameErr, fmt.Errorf(
				"removing empty backup directory: %w",
				removeErr,
			))
		}

		return nil, renameErr
	}

	return backup, nil
}

func (b *skillBackup) verify() error {
	info, err := b.target.Lstat(b.dir)
	if err != nil {
		return fmt.Errorf(
			"inspecting backup directory %q: %w",
			b.dir,
			err,
		)
	}

	if !info.IsDir() {
		return fmt.Errorf("expected a directory at %q", b.dir)
	}

	checksum, err := skillChecksum(b.target, b.path())
	if err != nil {
		return fmt.Errorf(
			"checking backup for skill %q at %q: %w",
			b.name,
			b.path(),
			err,
		)
	}

	if checksum != b.checksum {
		return fmt.Errorf(
			"backup for skill %q at %q has been modified",
			b.name,
			b.path(),
		)
	}

	return nil
}

func (b *skillBackup) restore() error {
	if err := b.verify(); err != nil {
		return err
	}

	_, err := b.target.Lstat(b.name)
	if err == nil {
		return fmt.Errorf(
			"cannot restore skill %q from %q: %w",
			b.name,
			b.path(),
			os.ErrExist,
		)
	}
	if !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf(
			"inspecting restore destination %q: %w",
			b.name,
			err,
		)
	}

	if err := b.target.Rename(b.path(), b.name); err != nil {
		return fmt.Errorf(
			"restoring skill %q from %q: %w",
			b.name,
			b.path(),
			err,
		)
	}

	if err := b.target.Remove(b.dir); err != nil {
		return fmt.Errorf(
			"removing empty backup directory %q: %w",
			b.dir,
			err,
		)
	}

	return nil
}

func (b *skillBackup) discard() error {
	if err := b.verify(); err != nil {
		return err
	}

	if err := b.target.RemoveAll(b.path()); err != nil {
		return fmt.Errorf(
			"removing backup for skill %q at %q: %w",
			b.name,
			b.path(),
			err,
		)
	}

	if err := b.target.Remove(b.dir); err != nil {
		return fmt.Errorf(
			"removing empty backup directory %q: %w",
			b.dir,
			err,
		)
	}

	return nil
}
