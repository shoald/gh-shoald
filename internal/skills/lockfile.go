package skills

import (
	"cmp"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
)

const (
	lockFileVersion = 1
	lockFilePath    = ".shoald/skills.lock.json"
)

type LockFile struct {
	Version int                    `json:"version"`
	Skills  map[string]LockedSkill `json:"skills"`
}

type LockedSkill struct {
	Category string `json:"category"`
	TreeSHA  string `json:"tree_sha"`
	Checksum string `json:"checksum"`
}

func newLockFile() *LockFile {
	return &LockFile{
		Version: lockFileVersion,
		Skills:  make(map[string]LockedSkill),
	}
}

func loadLockFile(root *os.Root) (*LockFile, error) {
	data, err := root.ReadFile(lockFilePath)
	if errors.Is(err, os.ErrNotExist) {
		return newLockFile(), nil
	}
	if err != nil {
		return nil, fmt.Errorf("reading lock file: %w", err)
	}

	var lock LockFile
	if err := json.Unmarshal(data, &lock); err != nil {
		return nil, fmt.Errorf("parsing lock file: %w", err)
	}

	if lock.Version != lockFileVersion {
		return nil, fmt.Errorf(
			"unsupported lock file version: %d",
			lock.Version,
		)
	}

	if lock.Skills == nil {
		return nil, errors.New("lock file is missing the skills map")
	}

	return &lock, nil
}

func saveLockFile(root *os.Root, lock *LockFile) error {
	data, err := json.MarshalIndent(lock, "", "  ")
	if err != nil {
		return fmt.Errorf("encoding lock file: %w", err)
	}

	data = append(data, '\n')

	dir := filepath.Dir(lockFilePath)
	if err := root.MkdirAll(dir, 0o750); err != nil {
		return fmt.Errorf("creating lock file directory: %w", err)
	}

	tmp := lockFilePath + ".tmp-" + rand.Text()

	f, err := root.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return fmt.Errorf("creating temporary lock file: %w", err)
	}

	defer func() {
		_ = root.Remove(tmp)
	}()

	if _, err := f.Write(data); err != nil {
		_ = f.Close()
		return fmt.Errorf("writing lock file: %w", err)
	}

	if err := f.Sync(); err != nil {
		_ = f.Close()
		return fmt.Errorf("syncing lock file: %w", err)
	}

	if err := f.Close(); err != nil {
		return fmt.Errorf("closing lock file: %w", err)
	}

	if err := root.Rename(tmp, lockFilePath); err != nil {
		return fmt.Errorf("replacing lock file: %w", err)
	}

	return nil
}

func (l *LockFile) Select(selection Selection) ([]Skill, error) {
	if err := selection.Validate(); err != nil {
		return nil, err
	}

	if selection.Name != "" {
		locked, ok := l.Skills[selection.Name]
		if !ok {
			return nil, fmt.Errorf(
				"skill %q is not installed",
				selection.Name,
			)
		}

		return []Skill{
			{
				Name:     selection.Name,
				Category: locked.Category,
				TreeSHA:  locked.TreeSHA,
			},
		}, nil
	}

	var selected []Skill

	for name, locked := range l.Skills {
		if !selection.All && locked.Category != selection.Category {
			continue
		}

		selected = append(selected, Skill{
			Name:     name,
			Category: locked.Category,
			TreeSHA:  locked.TreeSHA,
		})
	}

	if len(selected) == 0 && selection.Category != "" {
		return nil, fmt.Errorf(
			"no installed skills in category %q",
			selection.Category,
		)
	}

	slices.SortFunc(selected, func(a, b Skill) int {
		return cmp.Or(
			cmp.Compare(a.Category, b.Category),
			cmp.Compare(a.Name, b.Name),
		)
	})

	return selected, nil
}
