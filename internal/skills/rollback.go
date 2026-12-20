package skills

import (
	"errors"
	"fmt"
	"os"
	"slices"
)

type installedCopy struct {
	target   *os.Root
	name     string
	checksum string
}

type skillTransaction struct {
	created []installedCopy
	backups []*skillBackup
}

func (tx *skillTransaction) backup(
	target *os.Root,
	name, checksum string,
) error {
	backup, err := backupSkill(target, name, checksum)
	if err != nil {
		return err
	}

	tx.backups = append(tx.backups, backup)

	return nil
}

func (tx *skillTransaction) copy(
	stage, target *os.Root,
	name, checksum string,
) error {
	if err := copySkill(stage, target, name); err != nil {
		return err
	}

	tx.created = append(tx.created, installedCopy{
		target:   target,
		name:     name,
		checksum: checksum,
	})

	return nil
}

func (c installedCopy) remove() error {
	_, err := c.target.Lstat(c.name)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("inspecting installed copy: %w", err)
	}

	checksum, err := skillChecksum(c.target, c.name)
	if err != nil {
		return err
	}

	if checksum != c.checksum {
		return errors.New("installed copy has been modified")
	}

	if err := c.target.RemoveAll(c.name); err != nil {
		return fmt.Errorf("removing installed copy: %w", err)
	}

	return nil
}

func (tx *skillTransaction) rollback() error {
	var errs []error

	for _, c := range slices.Backward(tx.created) {
		if err := c.remove(); err != nil {
			errs = append(errs, fmt.Errorf(
				"rolling back skill %q in %q: %w",
				c.name,
				c.target.Name(),
				err,
			))
		}
	}

	for _, b := range slices.Backward(tx.backups) {
		if err := b.restore(); err != nil {
			errs = append(errs, fmt.Errorf(
				"restoring backup for skill %q in %q: %w",
				b.name,
				b.target.Name(),
				err,
			))
		}
	}

	tx.created = nil
	tx.backups = nil

	return errors.Join(errs...)
}

func (tx *skillTransaction) cleanup() error {
	var errs []error

	for _, b := range tx.backups {
		if err := b.discard(); err != nil {
			errs = append(errs, fmt.Errorf(
				"discarding backup for skill %q in %q: %w",
				b.name,
				b.target.Name(),
				err,
			))
		}
	}

	tx.created = nil
	tx.backups = nil

	return errors.Join(errs...)
}

func withSkillTransaction(
	fn func(tx *skillTransaction) error,
) error {
	tx := &skillTransaction{}

	if err := fn(tx); err != nil {
		return errors.Join(err, tx.rollback())
	}

	if err := tx.cleanup(); err != nil {
		return fmt.Errorf(
			"changes were applied, but backup cleanup failed: %w",
			err,
		)
	}

	return nil
}
