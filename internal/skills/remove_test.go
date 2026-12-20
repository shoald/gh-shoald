package skills

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestRemoveAction(t *testing.T) {
	tests := []struct {
		agents InstallationStatus
		claude InstallationStatus
		want   RemoveAction
	}{
		{Installed, Installed, RemoveSkill},
		{Installed, Modified, RemoveSkipModified},
		{Installed, Missing, RemoveSkill},
		{Modified, Installed, RemoveSkipModified},
		{Modified, Modified, RemoveSkipModified},
		{Modified, Missing, RemoveSkipModified},
		{Missing, Installed, RemoveSkill},
		{Missing, Modified, RemoveSkipModified},
		{Missing, Missing, RemoveLockEntry},
	}

	for _, tt := range tests {
		name := fmt.Sprintf("%s/%s", tt.agents, tt.claude)

		t.Run(name, func(t *testing.T) {
			state := SkillState{
				Agents: tt.agents,
				Claude: tt.claude,
			}

			got := removeAction(state)

			if got != tt.want {
				t.Errorf("got %q, want %q", got, tt.want)
			}
		})
	}
}

func TestPlanRemove(t *testing.T) {
	reviewCode := Skill{
		Name:     "review-code",
		Category: "git",
		TreeSHA:  "aaa",
	}

	writeADR := Skill{
		Name:     "write-adr",
		Category: "docs",
		TreeSHA:  "bbb",
	}

	createPR := Skill{
		Name:     "create-pull-request",
		Category: "git",
		TreeSHA:  "ccc",
	}

	type installation struct {
		skill  Skill
		agents InstallationStatus
		claude InstallationStatus
	}

	installed := SkillState{
		Agents: Installed,
		Claude: Installed,
	}

	removeReview := RemoveResult{
		Skill:  reviewCode,
		Before: installed,
		Action: RemoveSkill,
	}

	removeADR := RemoveResult{
		Skill:  writeADR,
		Before: installed,
		Action: RemoveSkill,
	}

	removePR := RemoveResult{
		Skill:  createPR,
		Before: installed,
		Action: RemoveSkill,
	}

	tests := []struct {
		name      string
		installed []installation
		selection Selection
		want      []RemoveResult
	}{
		{
			name:      "empty lock file",
			selection: Selection{All: true},
		},
		{
			name: "select a skill by name",
			installed: []installation{
				{reviewCode, Installed, Installed},
				{writeADR, Installed, Installed},
			},
			selection: Selection{Name: "review-code"},
			want:      []RemoveResult{removeReview},
		},
		{
			name: "select installed skills by category",
			installed: []installation{
				{reviewCode, Installed, Installed},
				{writeADR, Installed, Installed},
				{createPR, Installed, Installed},
			},
			selection: Selection{Category: "git"},
			want: []RemoveResult{
				removePR,
				removeReview,
			},
		},
		{
			name: "select all installed skills",
			installed: []installation{
				{reviewCode, Installed, Installed},
				{writeADR, Installed, Installed},
				{createPR, Installed, Installed},
			},
			selection: Selection{All: true},
			want: []RemoveResult{
				removeADR,
				removePR,
				removeReview,
			},
		},
		{
			name: "missing agents installation",
			installed: []installation{
				{reviewCode, Missing, Installed},
			},
			selection: Selection{All: true},
			want: []RemoveResult{
				{
					Skill: reviewCode,
					Before: SkillState{
						Agents: Missing,
						Claude: Installed,
					},
					Action: RemoveSkill,
				},
			},
		},
		{
			name: "missing Claude installation",
			installed: []installation{
				{reviewCode, Installed, Missing},
			},
			selection: Selection{All: true},
			want: []RemoveResult{
				{
					Skill: reviewCode,
					Before: SkillState{
						Agents: Installed,
						Claude: Missing,
					},
					Action: RemoveSkill,
				},
			},
		},
		{
			name: "both installations are missing",
			installed: []installation{
				{reviewCode, Missing, Missing},
			},
			selection: Selection{All: true},
			want: []RemoveResult{
				{
					Skill: reviewCode,
					Before: SkillState{
						Agents: Missing,
						Claude: Missing,
					},
					Action: RemoveLockEntry,
				},
			},
		},
		{
			name: "modified agents installation",
			installed: []installation{
				{reviewCode, Modified, Installed},
			},
			selection: Selection{All: true},
			want: []RemoveResult{
				{
					Skill: reviewCode,
					Before: SkillState{
						Agents: Modified,
						Claude: Installed,
					},
					Action: RemoveSkipModified,
				},
			},
		},
		{
			name: "modified Claude installation",
			installed: []installation{
				{reviewCode, Installed, Modified},
			},
			selection: Selection{All: true},
			want: []RemoveResult{
				{
					Skill: reviewCode,
					Before: SkillState{
						Agents: Installed,
						Claude: Modified,
					},
					Action: RemoveSkipModified,
				},
			},
		},
		{
			name: "modified installation with a missing copy",
			installed: []installation{
				{reviewCode, Modified, Missing},
			},
			selection: Selection{All: true},
			want: []RemoveResult{
				{
					Skill: reviewCode,
					Before: SkillState{
						Agents: Modified,
						Claude: Missing,
					},
					Action: RemoveSkipModified,
				},
			},
		},
		{
			name: "mixed results sorted by category and name",
			installed: []installation{
				{reviewCode, Installed, Installed},
				{writeADR, Modified, Installed},
				{createPR, Missing, Missing},
			},
			selection: Selection{All: true},
			want: []RemoveResult{
				{
					Skill: writeADR,
					Before: SkillState{
						Agents: Modified,
						Claude: Installed,
					},
					Action: RemoveSkipModified,
				},
				{
					Skill: createPR,
					Before: SkillState{
						Agents: Missing,
						Claude: Missing,
					},
					Action: RemoveLockEntry,
				},
				removeReview,
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			root := newTestRoot(t)
			lock := newLockFile()

			locked := testLockedSkill(t, newTestRoot(t))

			for _, entry := range tt.installed {
				skill := entry.skill

				lock.Skills[skill.Name] = LockedSkill{
					Category: skill.Category,
					TreeSHA:  skill.TreeSHA,
					Checksum: locked.Checksum,
				}

				agentsPath := filepath.Join(agentsDir, skill.Name)
				claudePath := filepath.Join(claudeDir, skill.Name)

				setupInstallation(t, root, agentsPath, entry.agents)
				setupInstallation(t, root, claudePath, entry.claude)
			}

			beforeLock := maps.Clone(lock.Skills)
			beforeFiles := readStage(t, root)

			got, err := planRemove(root, lock, tt.selection)
			if err != nil {
				t.Fatal(err)
			}

			if !slices.Equal(got, tt.want) {
				t.Errorf("got %+v, want %+v", got, tt.want)
			}

			if !maps.Equal(lock.Skills, beforeLock) {
				t.Error("planning modified the lock entries")
			}

			afterFiles := readStage(t, root)

			if !maps.Equal(beforeFiles, afterFiles) {
				t.Error("planning modified repository files")
			}
		})
	}
}

func TestPlanRemoveErrors(t *testing.T) {
	skill := Skill{
		Name:     "review-code",
		Category: "git",
		TreeSHA:  "aaa",
	}

	tests := []struct {
		name       string
		selection  Selection
		invalidDir string
		wantErr    string
	}{
		{
			name:    "empty selection",
			wantErr: "specify exactly one",
		},
		{
			name: "conflicting selection",
			selection: Selection{
				Name: "review-code",
				All:  true,
			},
			wantErr: "specify exactly one",
		},
		{
			name:      "skill is not installed",
			selection: Selection{Name: "unknown"},
			wantErr:   `skill "unknown" is not installed`,
		},
		{
			name:      "category has no installed skills",
			selection: Selection{Category: "docs"},
			wantErr:   `no installed skills in category "docs"`,
		},
		{
			name:       "invalid agents installation directory",
			selection:  Selection{All: true},
			invalidDir: agentsDir,
			wantErr:    `inspecting skill "review-code"`,
		},
		{
			name:       "invalid Claude installation directory",
			selection:  Selection{All: true},
			invalidDir: claudeDir,
			wantErr:    `inspecting skill "review-code"`,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			root := newTestRoot(t)
			lock := newLockFile()

			lock.Skills[skill.Name] = testLockedSkill(t, root)

			if tt.invalidDir != "" {
				if err := root.MkdirAll(tt.invalidDir, 0o750); err != nil {
					t.Fatal(err)
				}

				path := filepath.Join(tt.invalidDir, skill.Name)

				err := root.WriteFile(path, []byte("test"), 0o600)
				if err != nil {
					t.Fatal(err)
				}
			}

			got, err := planRemove(root, lock, tt.selection)

			if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
				t.Fatalf("expected error %q, got %v", tt.wantErr, err)
			}

			if got != nil {
				t.Errorf("expected nil results, got %+v", got)
			}
		})
	}
}

func TestPrepareRemoveLock(t *testing.T) {
	reviewCode := Skill{
		Name:     "review-code",
		Category: "git",
		TreeSHA:  "aaa",
	}

	writeADR := Skill{
		Name:     "write-adr",
		Category: "docs",
		TreeSHA:  "bbb",
	}

	createPR := Skill{
		Name:     "create-pull-request",
		Category: "git",
		TreeSHA:  "ccc",
	}

	unknown := Skill{
		Name:     "unknown",
		Category: "git",
		TreeSHA:  "ddd",
	}

	removeReview := RemoveResult{
		Skill:  reviewCode,
		Action: RemoveSkill,
	}

	removeADR := RemoveResult{
		Skill:  writeADR,
		Action: RemoveSkill,
	}

	removePR := RemoveResult{
		Skill:  createPR,
		Action: RemoveSkill,
	}

	tests := []struct {
		name    string
		results []RemoveResult
		removed []string
		wantErr string
	}{
		{
			name: "empty removal plan",
		},
		{
			name:    "remove a single skill",
			results: []RemoveResult{removeReview},
			removed: []string{reviewCode.Name},
		},
		{
			name:    "remove multiple skills",
			results: []RemoveResult{removeReview, removeADR},
			removed: []string{reviewCode.Name, writeADR.Name},
		},
		{
			name: "remove all installed skills",
			results: []RemoveResult{
				removeReview,
				removeADR,
				removePR,
			},
			removed: []string{
				reviewCode.Name,
				writeADR.Name,
				createPR.Name,
			},
		},
		{
			name: "remove a stale lock entry",
			results: []RemoveResult{
				{
					Skill:  reviewCode,
					Action: RemoveLockEntry,
				},
			},
			removed: []string{reviewCode.Name},
		},
		{
			name: "preserve a modified skill",
			results: []RemoveResult{
				{
					Skill:  reviewCode,
					Action: RemoveSkipModified,
				},
			},
		},
		{
			name: "preserve all modified skills",
			results: []RemoveResult{
				{
					Skill:  reviewCode,
					Action: RemoveSkipModified,
				},
				{
					Skill:  writeADR,
					Action: RemoveSkipModified,
				},
				{
					Skill:  createPR,
					Action: RemoveSkipModified,
				},
			},
		},
		{
			name: "remove skills and preserve modified installations",
			results: []RemoveResult{
				removeReview,
				{
					Skill:  writeADR,
					Action: RemoveSkipModified,
				},
				{
					Skill:  createPR,
					Action: RemoveLockEntry,
				},
			},
			removed: []string{reviewCode.Name, createPR.Name},
		},
		{
			name: "skill is not installed",
			results: []RemoveResult{
				{
					Skill:  unknown,
					Action: RemoveSkill,
				},
			},
			wantErr: `skill "unknown" is not installed`,
		},
		{
			name: "stale lock entry does not exist",
			results: []RemoveResult{
				{
					Skill:  unknown,
					Action: RemoveLockEntry,
				},
			},
			wantErr: `skill "unknown" is not installed`,
		},
		{
			name: "second skill is not installed",
			results: []RemoveResult{
				removeReview,
				{
					Skill:  unknown,
					Action: RemoveSkill,
				},
			},
			wantErr: `skill "unknown" is not installed`,
		},
		{
			name: "unknown remove action",
			results: []RemoveResult{
				{
					Skill:  reviewCode,
					Action: RemoveAction("unknown"),
				},
			},
			wantErr: `unknown remove action "unknown"`,
		},
		{
			name: "unknown action after a valid removal",
			results: []RemoveResult{
				removeReview,
				{
					Skill:  writeADR,
					Action: RemoveAction("unknown"),
				},
			},
			wantErr: `unknown remove action "unknown"`,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			lock := newLockFile()

			lock.Skills[reviewCode.Name] = LockedSkill{
				Category: reviewCode.Category,
				TreeSHA:  reviewCode.TreeSHA,
				Checksum: "review-checksum",
			}

			lock.Skills[writeADR.Name] = LockedSkill{
				Category: writeADR.Category,
				TreeSHA:  writeADR.TreeSHA,
				Checksum: "adr-checksum",
			}

			lock.Skills[createPR.Name] = LockedSkill{
				Category: createPR.Category,
				TreeSHA:  createPR.TreeSHA,
				Checksum: "pr-checksum",
			}

			before := maps.Clone(lock.Skills)
			version := lock.Version

			got, err := prepareRemoveLock(tt.results, lock)

			if !maps.Equal(lock.Skills, before) {
				t.Error("original lock entries were modified")
			}

			if lock.Version != version {
				t.Error("original lock file version was modified")
			}

			if tt.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
					t.Fatalf("expected error %q, got %v", tt.wantErr, err)
				}

				if got != nil {
					t.Errorf("expected nil lock file, got %+v", got)
				}

				return
			}

			if err != nil {
				t.Fatal(err)
			}

			if got == nil {
				t.Fatal("expected a lock file")
			}

			if got == lock {
				t.Error("expected a new lock file instance")
			}

			if got.Version != version {
				t.Errorf("got version %d, want %d", got.Version, version)
			}

			if got.Skills == nil {
				t.Fatal("expected a non-nil skills map")
			}

			want := maps.Clone(before)

			for _, name := range tt.removed {
				delete(want, name)
			}

			if !maps.Equal(got.Skills, want) {
				t.Errorf("got %+v, want %+v", got.Skills, want)
			}

			got.Skills["new-skill"] = LockedSkill{
				Category: "git",
				TreeSHA:  "new",
				Checksum: "new-checksum",
			}

			if !maps.Equal(lock.Skills, before) {
				t.Error("new and original lock files share the same map")
			}
		})
	}
}

func TestOpenRemoveTarget(t *testing.T) {
	tests := []struct {
		name        string
		dir         string
		setup       func(*os.Root) error
		wantMissing string
		wantErr     string
	}{
		{
			name: "existing agents directory",
			dir:  agentsDir,
			setup: func(root *os.Root) error {
				return root.MkdirAll(agentsDir, 0o750)
			},
		},
		{
			name: "existing Claude directory",
			dir:  claudeDir,
			setup: func(root *os.Root) error {
				return root.MkdirAll(claudeDir, 0o750)
			},
		},
		{
			name:        "missing parent directory",
			dir:         agentsDir,
			wantMissing: ".agents",
		},
		{
			name: "missing skills directory",
			dir:  claudeDir,
			setup: func(root *os.Root) error {
				return root.Mkdir(".claude", 0o750)
			},
			wantMissing: claudeDir,
		},
		{
			name: "parent is a regular file",
			dir:  agentsDir,
			setup: func(root *os.Root) error {
				return root.WriteFile(".agents", []byte("test"), 0o600)
			},
			wantErr: `expected a directory at ".agents"`,
		},
		{
			name: "skills directory is a regular file",
			dir:  claudeDir,
			setup: func(root *os.Root) error {
				if err := root.Mkdir(".claude", 0o750); err != nil {
					return err
				}

				return root.WriteFile(claudeDir, []byte("test"), 0o600)
			},
			wantErr: `expected a directory at ".claude/skills"`,
		},
		{
			name: "parent is a symlink",
			dir:  agentsDir,
			setup: func(root *os.Root) error {
				if err := root.MkdirAll("real/skills", 0o750); err != nil {
					return err
				}

				return root.Symlink("real", ".agents")
			},
			wantErr: `expected a directory at ".agents"`,
		},
		{
			name: "skills directory is a symlink",
			dir:  claudeDir,
			setup: func(root *os.Root) error {
				if err := root.MkdirAll(".claude/real", 0o750); err != nil {
					return err
				}

				return root.Symlink("real", claudeDir)
			},
			wantErr: `expected a directory at ".claude/skills"`,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			root := newTestRoot(t)

			if tt.setup != nil {
				if err := tt.setup(root); err != nil {
					t.Fatal(err)
				}
			}

			got, err := openRemoveTarget(root, tt.dir)

			if got != nil {
				defer got.Close()
			}

			if tt.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
					t.Fatalf("expected error %q, got %v", tt.wantErr, err)
				}

				if got != nil {
					t.Error("expected a nil target")
				}

				return
			}

			if err != nil {
				t.Fatal(err)
			}

			if tt.wantMissing != "" {
				if got != nil {
					t.Error("expected a nil target")
				}

				assertPathMissing(t, root, tt.wantMissing)
				return
			}

			if got == nil {
				t.Fatal("expected an open target")
			}

			want, err := root.Stat(tt.dir)
			if err != nil {
				t.Fatal(err)
			}

			actual, err := got.Stat(".")
			if err != nil {
				t.Fatal(err)
			}

			if !os.SameFile(actual, want) {
				t.Errorf("opened the wrong directory for %q", tt.dir)
			}
		})
	}
}

type applyRemoveFixture struct {
	root    *os.Root
	results []RemoveResult
	lock    *LockFile
	next    *LockFile
}

func setupApplyRemove(
	t *testing.T,
	results []RemoveResult,
) *applyRemoveFixture {
	t.Helper()

	root := newTestRoot(t)

	installed := make([]updateInstallation, 0, len(results))

	for _, result := range results {
		installed = append(installed, updateInstallation{
			skill:  result.Skill,
			agents: result.Before.Agents,
			claude: result.Before.Claude,
		})
	}

	lock := setupUpdateInstallations(t, root, installed)

	next, err := prepareRemoveLock(results, lock)
	if err != nil {
		t.Fatal(err)
	}

	return &applyRemoveFixture{
		root:    root,
		results: slices.Clone(results),
		lock:    lock,
		next:    next,
	}
}

func TestApplyRemove(t *testing.T) {
	reviewCode := Skill{
		Name:     "review-code",
		Category: "git",
		TreeSHA:  "aaa",
	}

	writeADR := Skill{
		Name:     "write-adr",
		Category: "docs",
		TreeSHA:  "bbb",
	}

	createPR := Skill{
		Name:     "create-pull-request",
		Category: "git",
		TreeSHA:  "ccc",
	}

	installed := SkillState{
		Agents: Installed,
		Claude: Installed,
	}

	removeReview := RemoveResult{
		Skill:  reviewCode,
		Before: installed,
		Action: RemoveSkill,
	}

	removeADR := RemoveResult{
		Skill:  writeADR,
		Before: installed,
		Action: RemoveSkill,
	}

	skipModified := RemoveResult{
		Skill: writeADR,
		Before: SkillState{
			Agents: Modified,
			Claude: Installed,
		},
		Action: RemoveSkipModified,
	}

	removeStale := RemoveResult{
		Skill: createPR,
		Before: SkillState{
			Agents: Missing,
			Claude: Missing,
		},
		Action: RemoveLockEntry,
	}

	tests := []struct {
		name        string
		results     []RemoveResult
		unrelated   bool
		wantMissing []string
	}{
		{
			name: "empty removal plan",
			wantMissing: []string{
				".agents",
				".claude",
				lockFilePath,
			},
		},
		{
			name:    "remove a single skill",
			results: []RemoveResult{removeReview},
		},
		{
			name:    "remove multiple skills",
			results: []RemoveResult{removeReview, removeADR},
		},
		{
			name: "remove only the Claude installation",
			results: []RemoveResult{
				{
					Skill: reviewCode,
					Before: SkillState{
						Agents: Missing,
						Claude: Installed,
					},
					Action: RemoveSkill,
				},
			},
			wantMissing: []string{".agents"},
		},
		{
			name: "remove only the agents installation",
			results: []RemoveResult{
				{
					Skill: reviewCode,
					Before: SkillState{
						Agents: Installed,
						Claude: Missing,
					},
					Action: RemoveSkill,
				},
			},
			wantMissing: []string{".claude"},
		},
		{
			name:        "remove a stale lock entry",
			results:     []RemoveResult{removeStale},
			wantMissing: []string{".agents", ".claude"},
		},
		{
			name:    "preserve a modified installation",
			results: []RemoveResult{skipModified},
		},
		{
			name:      "preserve unrelated skills",
			results:   []RemoveResult{removeReview},
			unrelated: true,
		},
		{
			name: "apply mixed removal actions",
			results: []RemoveResult{
				removeReview,
				skipModified,
				removeStale,
			},
			unrelated: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := setupApplyRemove(t, tt.results)

			if tt.unrelated {
				for _, dir := range []string{agentsDir, claudeDir} {
					path := filepath.Join(dir, "unrelated-skill")
					createTestSkill(t, f.root, path)
				}
			}

			before := readStage(t, f.root)
			original := maps.Clone(f.lock.Skills)
			expected := maps.Clone(f.next.Skills)

			err := applyRemove(
				t.Context(),
				f.root,
				f.results,
				f.lock,
				f.next,
			)
			if err != nil {
				t.Fatal(err)
			}

			assertNoBackupDirs(t, f.root)

			for _, path := range tt.wantMissing {
				assertPathMissing(t, f.root, path)
			}

			if !maps.Equal(f.lock.Skills, original) {
				t.Error("original lock entries were modified")
			}

			if !maps.Equal(f.next.Skills, expected) {
				t.Error("prepared lock entries were modified")
			}

			wantFiles := maps.Clone(before)

			for _, result := range tt.results {
				if result.Action == RemoveSkipModified {
					continue
				}

				name := result.Skill.Name

				for _, dir := range []string{agentsDir, claudeDir} {
					path := filepath.Join(dir, name)
					assertPathMissing(t, f.root, path)

					prefix := dir + "/" + name + "/"

					maps.DeleteFunc(wantFiles, func(path, _ string) bool {
						return strings.HasPrefix(path, prefix)
					})
				}
			}

			gotFiles := readStage(t, f.root)

			if maps.Equal(original, expected) {
				if !maps.Equal(gotFiles, before) {
					t.Error("files changed during a skipped removal")
				}

				return
			}

			if _, ok := gotFiles[lockFilePath]; !ok {
				t.Fatal("expected the lock file to exist")
			}

			delete(gotFiles, lockFilePath)
			delete(wantFiles, lockFilePath)

			if !maps.Equal(gotFiles, wantFiles) {
				t.Errorf("got files %v, want %v", gotFiles, wantFiles)
			}

			saved, err := loadLockFile(f.root)
			if err != nil {
				t.Fatal(err)
			}

			if saved.Version != f.next.Version {
				t.Errorf(
					"got version %d, want %d",
					saved.Version,
					f.next.Version,
				)
			}

			if !maps.Equal(saved.Skills, expected) {
				t.Errorf("got lock %+v, want %+v", saved.Skills, expected)
			}
		})
	}
}

func TestApplyRemoveErrors(t *testing.T) {
	reviewCode := Skill{
		Name:     "review-code",
		Category: "git",
		TreeSHA:  "aaa",
	}

	writeADR := Skill{
		Name:     "write-adr",
		Category: "docs",
		TreeSHA:  "bbb",
	}

	installed := SkillState{
		Agents: Installed,
		Claude: Installed,
	}

	removeReview := RemoveResult{
		Skill:  reviewCode,
		Before: installed,
		Action: RemoveSkill,
	}

	removeADR := RemoveResult{
		Skill:  writeADR,
		Before: installed,
		Action: RemoveSkill,
	}

	tests := []struct {
		name    string
		results []RemoveResult
		change  func(*applyRemoveFixture) error
		cancel  bool
		wantErr string
		wantIs  error
	}{
		{
			name:    "canceled context",
			results: []RemoveResult{removeReview},
			cancel:  true,
			wantIs:  context.Canceled,
		},
		{
			name:    "missing original lock entry",
			results: []RemoveResult{removeReview, removeADR},
			change: func(f *applyRemoveFixture) error {
				delete(f.lock.Skills, reviewCode.Name)
				return nil
			},
			wantErr: `skill "review-code" is not installed`,
		},
		{
			name:    "skill remains in the new lock file",
			results: []RemoveResult{removeReview, removeADR},
			change: func(f *applyRemoveFixture) error {
				name := reviewCode.Name
				f.next.Skills[name] = f.lock.Skills[name]
				return nil
			},
			wantErr: `skill "review-code" is still present`,
		},
		{
			name:    "unknown remove action",
			results: []RemoveResult{removeReview},
			change: func(f *applyRemoveFixture) error {
				f.results[0].Action = RemoveAction("unknown")
				return nil
			},
			wantErr: `unknown remove action "unknown"`,
		},
		{
			name:    "inconsistent removal plan",
			results: []RemoveResult{removeReview},
			change: func(f *applyRemoveFixture) error {
				f.results[0].Action = RemoveLockEntry
				return nil
			},
			wantErr: `inconsistent removal plan for skill "review-code"`,
		},
		{
			name:    "reject a modified installation in the removal plan",
			results: []RemoveResult{removeReview},
			change: func(f *applyRemoveFixture) error {
				f.results[0].Before.Claude = Modified
				return nil
			},
			wantErr: `inconsistent removal plan for skill "review-code"`,
		},
		{
			name:    "reject an unmanaged installation in the removal plan",
			results: []RemoveResult{removeReview},
			change: func(f *applyRemoveFixture) error {
				f.results[0].Before.Claude = Unmanaged
				return nil
			},
			wantErr: `cannot remove skill "review-code"`,
		},
		{
			name:    "agents installation changed after planning",
			results: []RemoveResult{removeReview},
			change: func(f *applyRemoveFixture) error {
				return f.root.WriteFile(
					".agents/skills/review-code/SKILL.md",
					[]byte("Local changes\n"),
					0o600,
				)
			},
			wantErr: "has been modified",
		},
		{
			name:    "Claude installation changed after planning",
			results: []RemoveResult{removeReview},
			change: func(f *applyRemoveFixture) error {
				return f.root.WriteFile(
					".claude/skills/review-code/SKILL.md",
					[]byte("Local changes\n"),
					0o600,
				)
			},
			wantErr: "has been modified",
		},
		{
			name:    "installation removed after planning",
			results: []RemoveResult{removeReview},
			change: func(f *applyRemoveFixture) error {
				return f.root.RemoveAll(".claude/skills/review-code")
			},
			wantErr: `backing up "review-code"`,
			wantIs:  os.ErrNotExist,
		},
		{
			name:    "installation directory removed after planning",
			results: []RemoveResult{removeReview},
			change: func(f *applyRemoveFixture) error {
				return f.root.RemoveAll(claudeDir)
			},
			wantErr: "installation directory",
			wantIs:  os.ErrNotExist,
		},
		{
			name: "missing installation appears after planning",
			results: []RemoveResult{
				{
					Skill: reviewCode,
					Before: SkillState{
						Agents: Installed,
						Claude: Missing,
					},
					Action: RemoveSkill,
				},
			},
			change: func(f *applyRemoveFixture) error {
				dir := filepath.Join(claudeDir, reviewCode.Name)

				if err := f.root.MkdirAll(dir, 0o750); err != nil {
					return err
				}

				return f.root.WriteFile(
					filepath.Join(dir, "SKILL.md"),
					[]byte("New local installation\n"),
					0o600,
				)
			},
			wantErr: "appeared in .claude/skills after planning",
		},
		{
			name: "installation appears before stale lock removal",
			results: []RemoveResult{
				{
					Skill: reviewCode,
					Before: SkillState{
						Agents: Missing,
						Claude: Missing,
					},
					Action: RemoveLockEntry,
				},
			},
			change: func(f *applyRemoveFixture) error {
				dir := filepath.Join(agentsDir, reviewCode.Name)

				if err := f.root.MkdirAll(dir, 0o750); err != nil {
					return err
				}

				return f.root.WriteFile(
					filepath.Join(dir, "SKILL.md"),
					[]byte("New local installation\n"),
					0o600,
				)
			},
			wantErr: "appeared in .agents/skills after planning",
		},
		{
			name:    "second skill backup fails",
			results: []RemoveResult{removeReview, removeADR},
			change: func(f *applyRemoveFixture) error {
				return f.root.WriteFile(
					".claude/skills/write-adr/SKILL.md",
					[]byte("Local changes\n"),
					0o600,
				)
			},
			wantErr: "has been modified",
		},
		{
			name:    "lock file failure after multiple removals",
			results: []RemoveResult{removeReview, removeADR},
			change: func(f *applyRemoveFixture) error {
				if err := f.root.Remove(lockFilePath); err != nil {
					return err
				}

				return f.root.Mkdir(lockFilePath, 0o750)
			},
			wantErr: "replacing lock file",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := setupApplyRemove(t, tt.results)

			createTestSkill(t, f.root, ".agents/skills/unrelated-skill")

			if tt.change != nil {
				if err := tt.change(f); err != nil {
					t.Fatal(err)
				}
			}

			before := readStage(t, f.root)
			original := maps.Clone(f.lock.Skills)
			expected := maps.Clone(f.next.Skills)

			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()

			if tt.cancel {
				cancel()
			}

			err := applyRemove(
				ctx,
				f.root,
				f.results,
				f.lock,
				f.next,
			)

			if err == nil {
				t.Fatal("expected a removal error")
			}

			if tt.wantErr != "" && !strings.Contains(err.Error(), tt.wantErr) {
				t.Errorf("expected error %q, got %v", tt.wantErr, err)
			}

			if tt.wantIs != nil && !errors.Is(err, tt.wantIs) {
				t.Errorf("expected %v, got %v", tt.wantIs, err)
			}

			if !maps.Equal(f.lock.Skills, original) {
				t.Error("original lock entries were modified")
			}

			if !maps.Equal(f.next.Skills, expected) {
				t.Error("prepared lock entries were modified")
			}

			after := readStage(t, f.root)

			if !maps.Equal(before, after) {
				t.Errorf(
					"repository files changed after rollback: got %v, want %v",
					after,
					before,
				)
			}

			assertNoBackupDirs(t, f.root)
		})
	}
}
