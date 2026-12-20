package skills

import (
	"fmt"
	"os"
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
