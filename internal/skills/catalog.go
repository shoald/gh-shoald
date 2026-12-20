package skills

import (
	"fmt"
	"strings"

	"github.com/cli/go-gh/v2/pkg/api"
)

type Catalog struct {
	CommitSHA string
	Skills    []Skill
}

type Selection struct {
	Name     string
	Category string
	All      bool
}

func discoverSkills(entries []treeEntry) ([]Skill, error) {
	trees := make(map[string]string)

	for _, entry := range entries {
		if entry.Type == "tree" {
			trees[entry.Path] = entry.SHA
		}
	}

	var skills []Skill
	seen := make(map[string]string)

	for _, entry := range entries {
		if entry.Type != "blob" {
			continue
		}

		// 100644: normal file
		// 100755: executable file
		// 040000: directory
		// 120000: symlink
		// 160000: submodule
		if entry.Mode != "100644" && entry.Mode != "100755" {
			continue
		}

		parts := strings.Split(entry.Path, "/")

		if len(parts) != 4 || parts[0] != "skills" || parts[3] != "SKILL.md" {
			continue
		}

		skill := Skill{
			Category: parts[1],
			Name:     parts[2],
		}

		if category, ok := seen[skill.Name]; ok {
			return nil, fmt.Errorf(
				"duplicate skill %q in categories %q and %q",
				skill.Name, category, skill.Category,
			)
		}

		sha, ok := trees[skill.Path()]
		if !ok {
			return nil, fmt.Errorf("missing tree for %q", skill.Path())
		}

		skill.TreeSHA = sha
		seen[skill.Name] = skill.Category
		skills = append(skills, skill)
	}

	return skills, nil
}

func FetchCatalog(client *api.RESTClient) (*Catalog, error) {
	commit, err := fetchCommit(client)
	if err != nil {
		return nil, err
	}

	entries, err := fetchTree(client, commit.Commit.Tree.SHA)
	if err != nil {
		return nil, err
	}

	skills, err := discoverSkills(entries)
	if err != nil {
		return nil, err
	}

	return &Catalog{
		CommitSHA: commit.SHA,
		Skills:    skills,
	}, nil
}

func (s Selection) Validate() error {
	count := 0

	if s.Name != "" {
		count++
	}

	if s.Category != "" {
		count++
	}

	if s.All {
		count++
	}

	if count != 1 {
		return fmt.Errorf(
			"specify exactly one skill name, category, or all",
		)
	}

	return nil
}

func (c *Catalog) Select(selection Selection) ([]Skill, error) {
	if err := selection.Validate(); err != nil {
		return nil, err
	}

	if selection.All {
		return c.Skills, nil
	}

	var selected []Skill

	for _, skill := range c.Skills {
		switch {
		case selection.Name != "" && skill.Name == selection.Name:
			return []Skill{skill}, nil

		case selection.Category != "" &&
			skill.Category == selection.Category:
			selected = append(selected, skill)
		}
	}

	if len(selected) == 0 {
		if selection.Name != "" {
			return nil, fmt.Errorf("unknown skill %q", selection.Name)
		}

		return nil, fmt.Errorf("unknown category %q", selection.Category)
	}

	return selected, nil
}
