package skills

import (
	"fmt"
	"os"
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
