package skills

import (
	"crypto/rand"
	"errors"
	"fmt"
	"os"
)

func withStagingDir(
	root *os.Root,
	fn func(stage *os.Root) error,
) (err error) {
	dir := ".shoald-skills-" + rand.Text()

	if err := root.Mkdir(dir, 0o700); err != nil {
		return fmt.Errorf("creating staging directory: %w", err)
	}

	defer func() {
		if removeErr := root.RemoveAll(dir); removeErr != nil {
			err = errors.Join(err, fmt.Errorf(
				"removing staging directory: %w",
				removeErr,
			))
		}
	}()

	stage, err := root.OpenRoot(dir)
	if err != nil {
		return fmt.Errorf("opening staging directory: %w", err)
	}

	defer func() {
		if closeErr := stage.Close(); closeErr != nil {
			err = errors.Join(err, fmt.Errorf(
				"closing staging directory: %w",
				closeErr,
			))
		}
	}()

	return fn(stage)
}
