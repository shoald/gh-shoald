package skills

import (
	"cmp"
	"fmt"
	"os"
	"slices"
)

type ListEntry struct {
	Skill     Skill
	State     SkillState
	InCatalog bool
}

func List(root *os.Root, catalog *Catalog) ([]ListEntry, error) {
	lock, err := loadLockFile(root)
	if err != nil {
		return nil, err
	}

	entries := make(map[string]ListEntry)

	for name, locked := range lock.Skills {
		entries[name] = ListEntry{
			Skill: Skill{
				Name:     name,
				Category: locked.Category,
				TreeSHA:  locked.TreeSHA,
			},
		}
	}

	for _, skill := range catalog.Skills {
		entries[skill.Name] = ListEntry{
			Skill:     skill,
			InCatalog: true,
		}
	}

	result := make([]ListEntry, 0, len(entries))

	for _, entry := range entries {
		state, err := inspectSkill(root, entry.Skill, lock)
		if err != nil {
			return nil, fmt.Errorf(
				"inspecting skill %q: %w",
				entry.Skill.Name,
				err,
			)
		}

		entry.State = *state
		result = append(result, entry)
	}

	slices.SortFunc(result, func(a, b ListEntry) int {
		return cmp.Or(
			cmp.Compare(a.Skill.Category, b.Skill.Category),
			cmp.Compare(a.Skill.Name, b.Skill.Name),
		)
	})

	return result, nil
}
