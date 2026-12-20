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

type installTransaction struct {
	created []installedCopy
}

func (tx *installTransaction) copy(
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

func (tx *installTransaction) rollback() error {
	var errs []error

	for i := range slices.Backward(tx.created) {
		c := tx.created[i]

		if err := c.remove(); err != nil {
			errs = append(errs, fmt.Errorf(
				"rolling back skill %q in %q: %w",
				c.name,
				c.target.Name(),
				err,
			))
		}
	}

	tx.created = nil

	return errors.Join(errs...)
}

func withInstallTransaction(
	fn func(tx *installTransaction) error,
) error {
	tx := &installTransaction{}

	if err := fn(tx); err != nil {
		return errors.Join(err, tx.rollback())
	}

	return nil
}
