package skills

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
)

type RemoveAction string

const (
	RemoveSkill        RemoveAction = "remove"
	RemoveLockEntry    RemoveAction = "remove lock entry"
	RemoveSkipModified RemoveAction = "modified"
)

type RemoveResult struct {
	Skill  Skill
	Before SkillState
	Action RemoveAction
}

func removeAction(state SkillState) RemoveAction {
	switch {
	case state.Agents == Modified || state.Claude == Modified:
		return RemoveSkipModified

	case state.Agents == Missing && state.Claude == Missing:
		return RemoveLockEntry

	default:
		return RemoveSkill
	}
}

func planRemove(
	root *os.Root,
	lock *LockFile,
	selection Selection,
) ([]RemoveResult, error) {
	selected, err := lock.Select(selection)
	if err != nil {
		return nil, err
	}

	results := make([]RemoveResult, 0, len(selected))

	for _, skill := range selected {
		state, err := inspectSkill(root, skill, lock)
		if err != nil {
			return nil, fmt.Errorf(
				"inspecting skill %q: %w",
				skill.Name,
				err,
			)
		}

		results = append(results, RemoveResult{
			Skill:  skill,
			Before: *state,
			Action: removeAction(*state),
		})
	}

	return results, nil
}

func prepareRemoveLock(
	results []RemoveResult,
	lock *LockFile,
) (*LockFile, error) {
	next := &LockFile{
		Version: lock.Version,
		Skills:  maps.Clone(lock.Skills),
	}

	for _, result := range results {
		switch result.Action {
		case RemoveSkipModified:
			continue

		case RemoveSkill, RemoveLockEntry:

		default:
			return nil, fmt.Errorf(
				"unknown remove action %q",
				result.Action,
			)
		}

		name := result.Skill.Name

		if _, ok := lock.Skills[name]; !ok {
			return nil, fmt.Errorf(
				"skill %q is not installed",
				name,
			)
		}

		delete(next.Skills, name)
	}

	return next, nil
}

func openRemoveTarget(root *os.Root, dir string) (*os.Root, error) {
	for _, path := range []string{filepath.Dir(dir), dir} {
		info, err := root.Lstat(path)

		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}

		if err != nil {
			return nil, fmt.Errorf("inspecting %q: %w", path, err)
		}

		if !info.IsDir() {
			return nil, fmt.Errorf("expected a directory at %q", path)
		}
	}

	target, err := root.OpenRoot(dir)
	if err != nil {
		return nil, fmt.Errorf("opening directory %q: %w", dir, err)
	}

	return target, nil
}

func applyRemove(
	ctx context.Context,
	root *os.Root,
	results []RemoveResult,
	lock, next *LockFile,
) error {
	if err := ctx.Err(); err != nil {
		return err
	}

	if maps.Equal(lock.Skills, next.Skills) {
		return nil
	}

	agents, err := openRemoveTarget(root, agentsDir)
	if err != nil {
		return err
	}
	if agents != nil {
		defer agents.Close()
	}

	claude, err := openRemoveTarget(root, claudeDir)
	if err != nil {
		return err
	}
	if claude != nil {
		defer claude.Close()
	}

	return withSkillTransaction(func(tx *skillTransaction) error {
		for _, result := range results {
			if err := ctx.Err(); err != nil {
				return err
			}

			switch result.Action {
			case RemoveSkipModified:
				continue

			case RemoveSkill, RemoveLockEntry:

			default:
				return fmt.Errorf(
					"unknown remove action %q",
					result.Action,
				)
			}

			name := result.Skill.Name

			locked, ok := lock.Skills[name]
			if !ok {
				return fmt.Errorf("skill %q is not installed", name)
			}

			if _, ok := next.Skills[name]; ok {
				return fmt.Errorf(
					"skill %q is still present in the new lock file",
					name,
				)
			}

			if result.Action != removeAction(result.Before) {
				return fmt.Errorf(
					"inconsistent removal plan for skill %q",
					name,
				)
			}

			targets := []struct {
				dir    string
				root   *os.Root
				status InstallationStatus
			}{
				{agentsDir, agents, result.Before.Agents},
				{claudeDir, claude, result.Before.Claude},
			}

			for _, target := range targets {
				if err := ctx.Err(); err != nil {
					return err
				}

				switch target.status {
				case Missing:
					path := filepath.Join(target.dir, name)

					_, err := root.Lstat(path)
					if errors.Is(err, os.ErrNotExist) {
						continue
					}
					if err != nil {
						return fmt.Errorf(
							"inspecting %q: %w",
							path,
							err,
						)
					}

					return fmt.Errorf(
						"skill %q appeared in %s after planning",
						name,
						target.dir,
					)

				case Installed:
					if target.root == nil {
						return fmt.Errorf(
							"installation directory %q is missing: %w",
							target.dir,
							os.ErrNotExist,
						)
					}

				default:
					return fmt.Errorf(
						"cannot remove skill %q in %s: %s",
						name,
						target.dir,
						target.status,
					)
				}

				err := tx.backup(target.root, name, locked.Checksum)
				if err != nil {
					return fmt.Errorf(
						"backing up %q in %s: %w",
						name,
						target.dir,
						err,
					)
				}
			}
		}

		if err := ctx.Err(); err != nil {
			return err
		}

		return saveLockFile(root, next)
	})
}

func Remove(
	ctx context.Context,
	root *os.Root,
	selection Selection,
) (_ []RemoveResult, err error) {
	guard, err := lockRepository(ctx, root)
	if err != nil {
		return nil, err
	}
	defer releaseRepository(guard, &err)

	lock, err := loadLockFile(root)
	if err != nil {
		return nil, err
	}

	results, err := planRemove(root, lock, selection)
	if err != nil {
		return nil, err
	}

	next, err := prepareRemoveLock(results, lock)
	if err != nil {
		return nil, err
	}

	if err := applyRemove(ctx, root, results, lock, next); err != nil {
		return nil, err
	}

	return results, nil
}
