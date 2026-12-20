package skills

import (
	"context"
	"fmt"
	"maps"
	"os"

	"github.com/cli/go-gh/v2/pkg/api"
)

type UpdateAction string

const (
	UpdateSkill        UpdateAction = "update"
	UpdateSkipCurrent  UpdateAction = "up to date"
	UpdateSkipModified UpdateAction = "modified"
	UpdateSkipMissing  UpdateAction = "missing"
	UpdateSkipRemoved  UpdateAction = "removed upstream"
)

type UpdateResult struct {
	Skill  Skill
	Before SkillState
	Action UpdateAction
}

func updateAction(state SkillState, inCatalog bool) UpdateAction {
	switch {
	case !inCatalog:
		return UpdateSkipRemoved

	case state.Agents == Modified || state.Claude == Modified:
		return UpdateSkipModified

	case state.UpdateAvailable:
		return UpdateSkill

	case state.Agents == Missing || state.Claude == Missing:
		return UpdateSkipMissing

	default:
		return UpdateSkipCurrent
	}
}

func planUpdate(
	root *os.Root,
	catalog *Catalog,
	lock *LockFile,
	selection Selection,
) ([]UpdateResult, error) {
	selected, err := lock.Select(selection)
	if err != nil {
		return nil, err
	}

	remote := make(map[string]Skill, len(catalog.Skills))

	for _, skill := range catalog.Skills {
		remote[skill.Name] = skill
	}

	results := make([]UpdateResult, 0, len(selected))

	for _, installed := range selected {
		skill, inCatalog := remote[installed.Name]

		if !inCatalog {
			skill = installed
		}

		state, err := inspectSkill(root, skill, lock)
		if err != nil {
			return nil, fmt.Errorf(
				"inspecting skill %q: %w",
				skill.Name,
				err,
			)
		}

		results = append(results, UpdateResult{
			Skill:  skill,
			Before: *state,
			Action: updateAction(*state, inCatalog),
		})
	}

	return results, nil
}

func skillsToUpdate(results []UpdateResult) []Skill {
	var selected []Skill

	for _, result := range results {
		if result.Action == UpdateSkill {
			selected = append(selected, result.Skill)
		}
	}

	return selected
}

func prepareUpdateLock(
	stage *os.Root,
	selected []Skill,
	lock *LockFile,
) (*LockFile, error) {
	next := &LockFile{
		Version: lock.Version,
		Skills:  maps.Clone(lock.Skills),
	}

	for _, skill := range selected {
		if _, ok := lock.Skills[skill.Name]; !ok {
			return nil, fmt.Errorf(
				"skill %q is not installed",
				skill.Name,
			)
		}

		checksum, err := skillChecksum(stage, skill.Name)
		if err != nil {
			return nil, fmt.Errorf(
				"calculating checksum for %q: %w",
				skill.Name,
				err,
			)
		}

		next.Skills[skill.Name] = LockedSkill{
			Category: skill.Category,
			TreeSHA:  skill.TreeSHA,
			Checksum: checksum,
		}
	}

	return next, nil
}

func applyUpdate(
	ctx context.Context,
	root, stage *os.Root,
	results []UpdateResult,
	lock, next *LockFile,
) error {
	if err := ctx.Err(); err != nil {
		return err
	}

	if maps.Equal(lock.Skills, next.Skills) {
		return nil
	}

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

			if result.Action != UpdateSkill {
				continue
			}

			name := result.Skill.Name

			locked, ok := lock.Skills[name]
			if !ok {
				return fmt.Errorf("skill %q is not installed", name)
			}

			updated, ok := next.Skills[name]
			if !ok {
				return fmt.Errorf(
					"missing updated lock entry for skill %q",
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
				switch target.status {
				case Missing:
					continue
				case Installed:
				default:
					return fmt.Errorf(
						"cannot update skill %q in %s: %s",
						name,
						target.dir,
						target.status,
					)
				}

				if err := ctx.Err(); err != nil {
					return err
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

			for _, target := range targets {
				if err := ctx.Err(); err != nil {
					return err
				}

				err := tx.copy(stage, target.root, name, updated.Checksum)
				if err != nil {
					return fmt.Errorf(
						"updating %q in %s: %w",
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

func Update(
	ctx context.Context,
	root *os.Root,
	client *api.RESTClient,
	catalog *Catalog,
	selection Selection,
) (_ []UpdateResult, err error) {
	guard, err := lockRepository(ctx, root)
	if err != nil {
		return nil, err
	}
	defer releaseRepository(guard, &err)

	lock, err := loadLockFile(root)
	if err != nil {
		return nil, err
	}

	results, err := planUpdate(root, catalog, lock, selection)
	if err != nil {
		return nil, err
	}

	pending := skillsToUpdate(results)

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

		next, err := prepareUpdateLock(stage, pending, lock)
		if err != nil {
			return err
		}

		return applyUpdate(ctx, root, stage, results, lock, next)
	})
	if err != nil {
		return nil, err
	}

	return results, nil
}
