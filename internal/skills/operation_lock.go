package skills

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
)

var errRepositoryBusy = errors.New(
	"another skill operation is in progress in this repository",
)

func lockRepository(ctx context.Context, root *os.Root) (io.Closer, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	guard, err := tryRepositoryLock(root)
	if err != nil {
		return nil, fmt.Errorf("locking skill operations: %w", err)
	}

	return guard, nil
}

func releaseRepository(guard io.Closer, operationErr *error) {
	if err := guard.Close(); err != nil {
		*operationErr = errors.Join(*operationErr, fmt.Errorf(
			"releasing skill operation lock: %w", err,
		))
	}
}
