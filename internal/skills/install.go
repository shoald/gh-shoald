package skills

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"

	"github.com/cli/go-gh/v2/pkg/api"
)

type InstallAction string

const (
	InstallNew      InstallAction = "install"
	RepairMissing   InstallAction = "repair"
	SkipInstalled   InstallAction = "already installed"
	SkipModified    InstallAction = "modified"
	SkipUnmanaged   InstallAction = "unmanaged"
	SkipNeedsUpdate InstallAction = "update required"
)

type InstallResult struct {
	Skill  Skill
	Before SkillState
	Action InstallAction
}

func installAction(state SkillState) InstallAction {
	switch {
	case state.Agents == Unmanaged || state.Claude == Unmanaged:
		return SkipUnmanaged

	case state.Agents == Modified || state.Claude == Modified:
		return SkipModified

	case state.Agents == Missing || state.Claude == Missing:
		if state.UpdateAvailable {
			return SkipNeedsUpdate
		}

		return RepairMissing

	case state.Agents == Installed && state.Claude == Installed:
		return SkipInstalled

	default:
		return InstallNew
	}
}

func planInstall(
	root *os.Root,
	selected []Skill,
	lock *LockFile,
) ([]InstallResult, error) {
	results := make([]InstallResult, 0, len(selected))

	for _, skill := range selected {
		state, err := inspectSkill(root, skill, lock)
		if err != nil {
			return nil, fmt.Errorf(
				"inspecting skill %q: %w",
				skill.Name,
				err,
			)
		}

		results = append(results, InstallResult{
			Skill:  skill,
			Before: *state,
			Action: installAction(*state),
		})
	}

	return results, nil
}

func skillsToDownload(results []InstallResult) []Skill {
	var selected []Skill

	for _, result := range results {
		switch result.Action {
		case InstallNew, RepairMissing:
			selected = append(selected, result.Skill)
		}
	}

	return selected
}

func openInstallTarget(root *os.Root, dir string) (*os.Root, error) {
	for _, path := range []string{filepath.Dir(dir), dir} {
		info, err := root.Lstat(path)

		if errors.Is(err, os.ErrNotExist) {
			if err := root.Mkdir(path, 0o750); err != nil {
				return nil, fmt.Errorf(
					"creating directory %q: %w",
					path,
					err,
				)
			}

			continue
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

func prepareInstallLock(
	stage *os.Root,
	selected []Skill,
	lock *LockFile,
) (*LockFile, error) {
	next := &LockFile{
		Version: lock.Version,
		Skills:  maps.Clone(lock.Skills),
	}

	for _, skill := range selected {
		checksum, err := skillChecksum(stage, skill.Name)
		if err != nil {
			return nil, fmt.Errorf(
				"calculating checksum for %q: %w",
				skill.Name,
				err,
			)
		}

		if locked, ok := lock.Skills[skill.Name]; ok {
			if locked.TreeSHA != skill.TreeSHA {
				return nil, fmt.Errorf(
					"tree SHA mismatch for skill %q",
					skill.Name,
				)
			}

			if locked.Checksum != checksum {
				return nil, fmt.Errorf(
					"checksum mismatch for skill %q",
					skill.Name,
				)
			}

			continue
		}

		next.Skills[skill.Name] = LockedSkill{
			Category: skill.Category,
			TreeSHA:  skill.TreeSHA,
			Checksum: checksum,
		}
	}

	return next, nil
}

func applyInstall(
	ctx context.Context,
	root, stage *os.Root,
	results []InstallResult,
	lock, next *LockFile,
) error {
	agents, err := openInstallTarget(root, agentsDir)
	if err != nil {
		return err
	}
	defer agents.Close()

	claude, err := openInstallTarget(root, claudeDir)
	if err != nil {
		return err
	}
	defer claude.Close()

	return withSkillTransaction(func(tx *skillTransaction) error {
		for _, result := range results {
			if err := ctx.Err(); err != nil {
				return err
			}

			switch result.Action {
			case InstallNew, RepairMissing:
			default:
				continue
			}

			name := result.Skill.Name
			checksum := next.Skills[name].Checksum

			if result.Before.Agents != Installed {
				if err := tx.copy(stage, agents, name, checksum); err != nil {
					return fmt.Errorf(
						"installing %q in %s: %w",
						name,
						agentsDir,
						err,
					)
				}
			}

			if result.Before.Claude != Installed {
				if err := tx.copy(stage, claude, name, checksum); err != nil {
					return fmt.Errorf(
						"installing %q in %s: %w",
						name,
						claudeDir,
						err,
					)
				}
			}
		}

		if err := ctx.Err(); err != nil {
			return err
		}

		if maps.Equal(lock.Skills, next.Skills) {
			return nil
		}

		return saveLockFile(root, next)
	})
}

func Install(
	ctx context.Context,
	root *os.Root,
	client *api.RESTClient,
	catalog *Catalog,
	selection Selection,
) (_ []InstallResult, err error) {
	selected, err := catalog.Select(selection)
	if err != nil {
		return nil, err
	}

	guard, err := lockRepository(ctx, root)
	if err != nil {
		return nil, err
	}
	defer releaseRepository(guard, &err)

	lock, err := loadLockFile(root)
	if err != nil {
		return nil, err
	}

	results, err := planInstall(root, selected, lock)
	if err != nil {
		return nil, err
	}

	pending := skillsToDownload(results)

	if len(pending) == 0 {
		return results, nil
	}

	err = withStagingDir(root, func(stage *os.Root) error {
		err := downloadSkills(
			ctx,
			client,
			catalog.CommitSHA,
			pending,
			stage,
		)
		if err != nil {
			return err
		}

		next, err := prepareInstallLock(stage, pending, lock)
		if err != nil {
			return err
		}

		return applyInstall(ctx, root, stage, results, lock, next)
	})
	if err != nil {
		return nil, err
	}

	return results, nil
}
