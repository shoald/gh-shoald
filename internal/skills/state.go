package skills

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

type InstallationStatus string

const (
	NotInstalled InstallationStatus = "not installed"
	Installed    InstallationStatus = "installed"
	Modified     InstallationStatus = "modified"
	Missing      InstallationStatus = "missing"
	Unmanaged    InstallationStatus = "unmanaged"
)

type SkillState struct {
	Agents          InstallationStatus
	Claude          InstallationStatus
	UpdateAvailable bool
}

const (
	agentsDir = ".agents/skills"
	claudeDir = ".claude/skills"
)

func inspectInstallation(
	root *os.Root,
	dir string,
	locked LockedSkill,
	managed bool,
) (InstallationStatus, error) {
	info, err := root.Lstat(dir)
	if errors.Is(err, os.ErrNotExist) {
		if managed {
			return Missing, nil
		}
		return NotInstalled, nil
	}
	if err != nil {
		return "", fmt.Errorf("inspecting %q: %w", dir, err)
	}

	if !managed {
		return Unmanaged, nil
	}

	if !info.IsDir() {
		return "", fmt.Errorf("expected a directory at %q", dir)
	}

	checksum, err := skillChecksum(root, dir)
	if err != nil {
		return "", err
	}

	if checksum != locked.Checksum {
		return Modified, nil
	}

	return Installed, nil
}

func inspectSkill(
	root *os.Root,
	skill Skill,
	lock *LockFile,
) (*SkillState, error) {
	locked, managed := lock.Skills[skill.Name]

	agents, err := inspectInstallation(
		root,
		filepath.Join(agentsDir, skill.Name),
		locked,
		managed,
	)
	if err != nil {
		return nil, err
	}

	claude, err := inspectInstallation(
		root,
		filepath.Join(claudeDir, skill.Name),
		locked,
		managed,
	)
	if err != nil {
		return nil, err
	}

	return &SkillState{
		Agents:          agents,
		Claude:          claude,
		UpdateAvailable: managed && locked.TreeSHA != skill.TreeSHA,
	}, nil
}
