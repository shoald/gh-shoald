package skills

import (
	"errors"
	"os"
)

func publishDirectory(target *os.Root, tmp, name string) error {
	_, err := target.Lstat(name)
	if err == nil {
		return os.ErrExist
	}
	if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return target.Rename(tmp, name)
}
