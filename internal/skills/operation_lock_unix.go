//go:build darwin || dragonfly || freebsd || linux || netbsd || openbsd

package skills

import (
	"errors"
	"io"
	"os"

	"golang.org/x/sys/unix"
)

func tryRepositoryLock(root *os.Root) (io.Closer, error) {
	dir, err := root.Open(".")
	if err != nil {
		return nil, err
	}

	if err := unix.Flock(int(dir.Fd()), unix.LOCK_EX|unix.LOCK_NB); err != nil {
		_ = dir.Close()
		if errors.Is(err, unix.EWOULDBLOCK) {
			return nil, errRepositoryBusy
		}
		return nil, err
	}

	return dir, nil
}
