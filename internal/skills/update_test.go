package skills

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestUpdateAction(t *testing.T) {
	tests := []struct {
		agents          InstallationStatus
		claude          InstallationStatus
		updateAvailable bool
		inCatalog       bool
		want            UpdateAction
	}{
		// Without an available update.
		{Installed, Installed, false, true, UpdateSkipCurrent},
		{Installed, Modified, false, true, UpdateSkipModified},
		{Installed, Missing, false, true, UpdateSkipMissing},
		{Modified, Installed, false, true, UpdateSkipModified},
		{Modified, Modified, false, true, UpdateSkipModified},
		{Modified, Missing, false, true, UpdateSkipModified},
		{Missing, Installed, false, true, UpdateSkipMissing},
		{Missing, Modified, false, true, UpdateSkipModified},
		{Missing, Missing, false, true, UpdateSkipMissing},

		// With an available update.
		{Installed, Installed, true, true, UpdateSkill},
		{Installed, Modified, true, true, UpdateSkipModified},
		{Installed, Missing, true, true, UpdateSkill},
		{Modified, Installed, true, true, UpdateSkipModified},
		{Modified, Modified, true, true, UpdateSkipModified},
		{Modified, Missing, true, true, UpdateSkipModified},
		{Missing, Installed, true, true, UpdateSkill},
		{Missing, Modified, true, true, UpdateSkipModified},
		{Missing, Missing, true, true, UpdateSkill},

		// Removed from the remote catalog.
		{Installed, Installed, false, false, UpdateSkipRemoved},
		{Installed, Modified, false, false, UpdateSkipRemoved},
		{Installed, Missing, false, false, UpdateSkipRemoved},
		{Modified, Installed, false, false, UpdateSkipRemoved},
		{Modified, Modified, false, false, UpdateSkipRemoved},
		{Modified, Missing, false, false, UpdateSkipRemoved},
		{Missing, Installed, false, false, UpdateSkipRemoved},
		{Missing, Modified, false, false, UpdateSkipRemoved},
		{Missing, Missing, false, false, UpdateSkipRemoved},
	}

	for _, tt := range tests {
		name := fmt.Sprintf(
			"%s/%s/update=%t/catalog=%t",
			tt.agents,
			tt.claude,
			tt.updateAvailable,
			tt.inCatalog,
		)

		t.Run(name, func(t *testing.T) {
			state := SkillState{
				Agents:          tt.agents,
				Claude:          tt.claude,
				UpdateAvailable: tt.updateAvailable,
			}

			got := updateAction(state, tt.inCatalog)

			if got != tt.want {
				t.Errorf("got %q, want %q", got, tt.want)
			}
		})
	}
}

func TestPlanUpdate(t *testing.T) {
	reviewCode := Skill{
		Name:     "review-code",
		Category: "git",
		TreeSHA:  "aaa",
	}

	updatedReviewCode := Skill{
		Name:     "review-code",
		Category: "git",
		TreeSHA:  "bbb",
	}

	writeADR := Skill{
		Name:     "write-adr",
		Category: "docs",
		TreeSHA:  "ccc",
	}

	createPR := Skill{
		Name:     "create-pull-request",
		Category: "git",
		TreeSHA:  "ddd",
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

	updateAvailable := SkillState{
		Agents:          Installed,
		Claude:          Installed,
		UpdateAvailable: true,
	}

	tests := []struct {
		name      string
		installed []installation
		catalog   []Skill
		selection Selection
		want      []UpdateResult
	}{
		{
			name:      "empty lock file",
			catalog:   []Skill{reviewCode, writeADR},
			selection: Selection{All: true},
		},
		{
			name: "already up to date",
			installed: []installation{
				{reviewCode, Installed, Installed},
			},
			catalog:   []Skill{reviewCode},
			selection: Selection{Name: "review-code"},
			want: []UpdateResult{
				{
					Skill:  reviewCode,
					Before: installed,
					Action: UpdateSkipCurrent,
				},
			},
		},
		{
			name: "update available",
			installed: []installation{
				{reviewCode, Installed, Installed},
			},
			catalog:   []Skill{updatedReviewCode},
			selection: Selection{Name: "review-code"},
			want: []UpdateResult{
				{
					Skill:  updatedReviewCode,
					Before: updateAvailable,
					Action: UpdateSkill,
				},
			},
		},
		{
			name: "modified installation with available update",
			installed: []installation{
				{reviewCode, Modified, Installed},
			},
			catalog:   []Skill{updatedReviewCode},
			selection: Selection{All: true},
			want: []UpdateResult{
				{
					Skill: updatedReviewCode,
					Before: SkillState{
						Agents:          Modified,
						Claude:          Installed,
						UpdateAvailable: true,
					},
					Action: UpdateSkipModified,
				},
			},
		},
		{
			name: "missing installation without an available update",
			installed: []installation{
				{reviewCode, Installed, Missing},
			},
			catalog:   []Skill{reviewCode},
			selection: Selection{All: true},
			want: []UpdateResult{
				{
					Skill: reviewCode,
					Before: SkillState{
						Agents: Installed,
						Claude: Missing,
					},
					Action: UpdateSkipMissing,
				},
			},
		},
		{
			name: "missing installation with an available update",
			installed: []installation{
				{reviewCode, Missing, Installed},
			},
			catalog:   []Skill{updatedReviewCode},
			selection: Selection{All: true},
			want: []UpdateResult{
				{
					Skill: updatedReviewCode,
					Before: SkillState{
						Agents:          Missing,
						Claude:          Installed,
						UpdateAvailable: true,
					},
					Action: UpdateSkill,
				},
			},
		},
		{
			name: "both installations are missing",
			installed: []installation{
				{reviewCode, Missing, Missing},
			},
			catalog:   []Skill{updatedReviewCode},
			selection: Selection{All: true},
			want: []UpdateResult{
				{
					Skill: updatedReviewCode,
					Before: SkillState{
						Agents:          Missing,
						Claude:          Missing,
						UpdateAvailable: true,
					},
					Action: UpdateSkill,
				},
			},
		},
		{
			name: "skill removed upstream",
			installed: []installation{
				{reviewCode, Installed, Installed},
			},
			catalog:   []Skill{writeADR},
			selection: Selection{All: true},
			want: []UpdateResult{
				{
					Skill:  reviewCode,
					Before: installed,
					Action: UpdateSkipRemoved,
				},
			},
		},
		{
			name: "modified skill removed upstream",
			installed: []installation{
				{reviewCode, Modified, Missing},
			},
			selection: Selection{All: true},
			want: []UpdateResult{
				{
					Skill: reviewCode,
					Before: SkillState{
						Agents: Modified,
						Claude: Missing,
					},
					Action: UpdateSkipRemoved,
				},
			},
		},
		{
			name: "ignore skills that are only in the remote catalog",
			installed: []installation{
				{reviewCode, Installed, Installed},
			},
			catalog:   []Skill{updatedReviewCode, writeADR, createPR},
			selection: Selection{All: true},
			want: []UpdateResult{
				{
					Skill:  updatedReviewCode,
					Before: updateAvailable,
					Action: UpdateSkill,
				},
			},
		},
		{
			name: "select installed skills by category",
			installed: []installation{
				{reviewCode, Installed, Installed},
				{writeADR, Installed, Installed},
				{createPR, Installed, Installed},
			},
			catalog:   []Skill{updatedReviewCode, writeADR, createPR},
			selection: Selection{Category: "git"},
			want: []UpdateResult{
				{
					Skill:  createPR,
					Before: installed,
					Action: UpdateSkipCurrent,
				},
				{
					Skill:  updatedReviewCode,
					Before: updateAvailable,
					Action: UpdateSkill,
				},
			},
		},
		{
			name: "mixed results sorted by category and name",
			installed: []installation{
				{reviewCode, Installed, Installed},
				{writeADR, Installed, Installed},
				{createPR, Installed, Installed},
			},
			catalog:   []Skill{updatedReviewCode, writeADR},
			selection: Selection{All: true},
			want: []UpdateResult{
				{
					Skill:  writeADR,
					Before: installed,
					Action: UpdateSkipCurrent,
				},
				{
					Skill:  createPR,
					Before: installed,
					Action: UpdateSkipRemoved,
				},
				{
					Skill:  updatedReviewCode,
					Before: updateAvailable,
					Action: UpdateSkill,
				},
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			root := newTestRoot(t)
			lock := newLockFile()

			locked := testLockedSkill(t, root)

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

			catalog := &Catalog{Skills: tt.catalog}

			got, err := planUpdate(root, catalog, lock, tt.selection)
			if err != nil {
				t.Fatal(err)
			}

			if !slices.Equal(got, tt.want) {
				t.Errorf("got %+v, want %+v", got, tt.want)
			}
		})
	}
}

func TestPlanUpdateErrors(t *testing.T) {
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

				if err := root.WriteFile(path, []byte("test"), 0o600); err != nil {
					t.Fatal(err)
				}
			}

			catalog := &Catalog{Skills: []Skill{skill}}

			got, err := planUpdate(root, catalog, lock, tt.selection)

			if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
				t.Fatalf("expected error %q, got %v", tt.wantErr, err)
			}

			if got != nil {
				t.Errorf("expected nil results, got %+v", got)
			}
		})
	}
}

func TestSkillsToUpdate(t *testing.T) {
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

	tests := []struct {
		name    string
		results []UpdateResult
		want    []Skill
	}{
		{
			name: "empty results",
		},
		{
			name: "single update",
			results: []UpdateResult{
				{Skill: reviewCode, Action: UpdateSkill},
			},
			want: []Skill{reviewCode},
		},
		{
			name: "no pending updates",
			results: []UpdateResult{
				{Skill: reviewCode, Action: UpdateSkipCurrent},
				{Skill: writeADR, Action: UpdateSkipModified},
				{Skill: createPR, Action: UpdateSkipRemoved},
			},
		},
		{
			name: "skip missing installations",
			results: []UpdateResult{
				{Skill: reviewCode, Action: UpdateSkipMissing},
			},
		},
		{
			name: "mixed results",
			results: []UpdateResult{
				{Skill: reviewCode, Action: UpdateSkill},
				{Skill: writeADR, Action: UpdateSkipModified},
				{Skill: createPR, Action: UpdateSkill},
			},
			want: []Skill{reviewCode, createPR},
		},
		{
			name: "preserve update order",
			results: []UpdateResult{
				{Skill: writeADR, Action: UpdateSkill},
				{Skill: createPR, Action: UpdateSkill},
				{Skill: reviewCode, Action: UpdateSkill},
			},
			want: []Skill{writeADR, createPR, reviewCode},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := skillsToUpdate(tt.results)

			if !slices.Equal(got, tt.want) {
				t.Errorf("got %+v, want %+v", got, tt.want)
			}
		})
	}
}

func TestPrepareUpdateLock(t *testing.T) {
	reviewCode := Skill{
		Name:     "review-code",
		Category: "git",
		TreeSHA:  "bbb",
	}

	writeADR := Skill{
		Name:     "write-adr",
		Category: "docs",
		TreeSHA:  "ddd",
	}

	movedReviewCode := Skill{
		Name:     "review-code",
		Category: "development",
		TreeSHA:  "eee",
	}

	unknown := Skill{
		Name:     "unknown",
		Category: "git",
		TreeSHA:  "fff",
	}

	tests := []struct {
		name         string
		selected     []Skill
		staged       []Skill
		sameChecksum bool
		invalidDir   bool
		wantErr      string
	}{
		{
			name: "empty selection",
		},
		{
			name:     "update a single skill",
			selected: []Skill{reviewCode},
			staged:   []Skill{reviewCode},
		},
		{
			name:     "update multiple skills",
			selected: []Skill{reviewCode, writeADR},
			staged:   []Skill{reviewCode, writeADR},
		},
		{
			name:     "update skill category",
			selected: []Skill{movedReviewCode},
			staged:   []Skill{movedReviewCode},
		},
		{
			name:         "different tree SHA with unchanged checksum",
			selected:     []Skill{reviewCode},
			staged:       []Skill{reviewCode},
			sameChecksum: true,
		},
		{
			name:     "ignore staged skills that are not selected",
			selected: []Skill{reviewCode},
			staged:   []Skill{reviewCode, writeADR},
		},
		{
			name:     "skill is not installed",
			selected: []Skill{unknown},
			staged:   []Skill{unknown},
			wantErr:  `skill "unknown" is not installed`,
		},
		{
			name:     "missing staged skill",
			selected: []Skill{reviewCode},
			wantErr:  `calculating checksum for "review-code"`,
		},
		{
			name:       "staged skill is a regular file",
			selected:   []Skill{reviewCode},
			invalidDir: true,
			wantErr:    "expected a directory",
		},
		{
			name:     "second skill is not installed",
			selected: []Skill{reviewCode, unknown},
			staged:   []Skill{reviewCode, unknown},
			wantErr:  `skill "unknown" is not installed`,
		},
		{
			name:     "second staged skill is missing",
			selected: []Skill{reviewCode, writeADR},
			staged:   []Skill{reviewCode},
			wantErr:  `calculating checksum for "write-adr"`,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			stage := newTestRoot(t)
			lock := newLockFile()

			lock.Skills[reviewCode.Name] = LockedSkill{
				Category: "git",
				TreeSHA:  "aaa",
				Checksum: "old-review-checksum",
			}

			lock.Skills[writeADR.Name] = LockedSkill{
				Category: "docs",
				TreeSHA:  "ccc",
				Checksum: "old-adr-checksum",
			}

			checksums := make(map[string]string)

			for _, skill := range tt.staged {
				createTestSkill(t, stage, skill.Name)

				path := filepath.Join(skill.Name, "SKILL.md")
				content := []byte("Updated " + skill.Name + "\n")

				if err := stage.WriteFile(path, content, 0o600); err != nil {
					t.Fatal(err)
				}

				checksum, err := skillChecksum(stage, skill.Name)
				if err != nil {
					t.Fatal(err)
				}

				checksums[skill.Name] = checksum
			}

			if tt.sameChecksum {
				locked := lock.Skills[reviewCode.Name]
				locked.Checksum = checksums[reviewCode.Name]
				lock.Skills[reviewCode.Name] = locked
			}

			if tt.invalidDir {
				err := stage.WriteFile(
					reviewCode.Name,
					[]byte("invalid directory"),
					0o600,
				)
				if err != nil {
					t.Fatal(err)
				}
			}

			before := maps.Clone(lock.Skills)
			version := lock.Version

			got, err := prepareUpdateLock(stage, tt.selected, lock)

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

			want := maps.Clone(before)

			for _, skill := range tt.selected {
				want[skill.Name] = LockedSkill{
					Category: skill.Category,
					TreeSHA:  skill.TreeSHA,
					Checksum: checksums[skill.Name],
				}
			}

			if !maps.Equal(got.Skills, want) {
				t.Errorf("got %+v, want %+v", got.Skills, want)
			}

			delete(got.Skills, reviewCode.Name)

			if !maps.Equal(lock.Skills, before) {
				t.Error("new and original lock files share the same map")
			}
		})
	}
}

type applyUpdateFixture struct {
	root  *os.Root
	stage *os.Root
	lock  *LockFile
	next  *LockFile
}

func setupApplyUpdate(
	t *testing.T,
	results []UpdateResult,
) *applyUpdateFixture {
	t.Helper()

	root := newTestRoot(t)
	stage := newTestRoot(t)
	lock := newLockFile()

	original := testLockedSkill(t, newTestRoot(t))

	for _, result := range results {
		skill := result.Skill

		locked := LockedSkill{
			Category: skill.Category,
			TreeSHA:  skill.TreeSHA,
			Checksum: original.Checksum,
		}

		if result.Before.UpdateAvailable {
			locked.TreeSHA = "old-" + skill.TreeSHA
		}

		lock.Skills[skill.Name] = locked

		agentsPath := filepath.Join(agentsDir, skill.Name)
		claudePath := filepath.Join(claudeDir, skill.Name)

		setupInstallation(t, root, agentsPath, result.Before.Agents)
		setupInstallation(t, root, claudePath, result.Before.Claude)

		if result.Action != UpdateSkill {
			continue
		}

		createTestSkill(t, stage, skill.Name)

		path := filepath.Join(skill.Name, "SKILL.md")
		content := []byte("Updated " + skill.Name + "\n")

		if err := stage.WriteFile(path, content, 0o600); err != nil {
			t.Fatal(err)
		}
	}

	if err := saveLockFile(root, lock); err != nil {
		t.Fatal(err)
	}

	pending := skillsToUpdate(results)

	next, err := prepareUpdateLock(stage, pending, lock)
	if err != nil {
		t.Fatal(err)
	}

	return &applyUpdateFixture{
		root:  root,
		stage: stage,
		lock:  lock,
		next:  next,
	}
}

func assertNoBackupDirs(t *testing.T, root *os.Root) {
	t.Helper()

	for _, dir := range []string{agentsDir, claudeDir} {
		entries, err := fs.ReadDir(root.FS(), dir)

		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			t.Fatal(err)
		}

		for _, entry := range entries {
			if strings.HasPrefix(entry.Name(), ".shoald-backup-") {
				t.Errorf(
					"unexpected backup directory %q in %q",
					entry.Name(),
					dir,
				)
			}
		}
	}
}

func TestApplyUpdate(t *testing.T) {
	reviewCode := Skill{
		Name:     "review-code",
		Category: "git",
		TreeSHA:  "bbb",
	}

	writeADR := Skill{
		Name:     "write-adr",
		Category: "docs",
		TreeSHA:  "ddd",
	}

	updateAvailable := SkillState{
		Agents:          Installed,
		Claude:          Installed,
		UpdateAvailable: true,
	}

	updateReview := UpdateResult{
		Skill:  reviewCode,
		Before: updateAvailable,
		Action: UpdateSkill,
	}

	updateADR := UpdateResult{
		Skill:  writeADR,
		Before: updateAvailable,
		Action: UpdateSkill,
	}

	tests := []struct {
		name    string
		results []UpdateResult
	}{
		{
			name: "empty update plan",
		},
		{
			name:    "update a single skill",
			results: []UpdateResult{updateReview},
		},
		{
			name:    "update multiple skills",
			results: []UpdateResult{updateReview, updateADR},
		},
		{
			name: "restore missing agents installation",
			results: []UpdateResult{
				{
					Skill: reviewCode,
					Before: SkillState{
						Agents:          Missing,
						Claude:          Installed,
						UpdateAvailable: true,
					},
					Action: UpdateSkill,
				},
			},
		},
		{
			name: "restore missing Claude installation",
			results: []UpdateResult{
				{
					Skill: reviewCode,
					Before: SkillState{
						Agents:          Installed,
						Claude:          Missing,
						UpdateAvailable: true,
					},
					Action: UpdateSkill,
				},
			},
		},
		{
			name: "restore both missing installations",
			results: []UpdateResult{
				{
					Skill: reviewCode,
					Before: SkillState{
						Agents:          Missing,
						Claude:          Missing,
						UpdateAvailable: true,
					},
					Action: UpdateSkill,
				},
			},
		},
		{
			name: "already up to date",
			results: []UpdateResult{
				{
					Skill: reviewCode,
					Before: SkillState{
						Agents: Installed,
						Claude: Installed,
					},
					Action: UpdateSkipCurrent,
				},
			},
		},
		{
			name: "preserve modified installations",
			results: []UpdateResult{
				{
					Skill: reviewCode,
					Before: SkillState{
						Agents:          Modified,
						Claude:          Installed,
						UpdateAvailable: true,
					},
					Action: UpdateSkipModified,
				},
				updateADR,
			},
		},
		{
			name: "preserve skills removed upstream",
			results: []UpdateResult{
				{
					Skill: reviewCode,
					Before: SkillState{
						Agents: Installed,
						Claude: Installed,
					},
					Action: UpdateSkipRemoved,
				},
				updateADR,
			},
		},
		{
			name: "preserve missing installations without updates",
			results: []UpdateResult{
				{
					Skill: reviewCode,
					Before: SkillState{
						Agents: Installed,
						Claude: Missing,
					},
					Action: UpdateSkipMissing,
				},
				updateADR,
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := setupApplyUpdate(t, tt.results)

			createTestSkill(t, f.root, ".agents/skills/unrelated-skill")

			before := readStage(t, f.root)
			original := maps.Clone(f.lock.Skills)

			err := applyUpdate(
				t.Context(),
				f.root,
				f.stage,
				tt.results,
				f.lock,
				f.next,
			)
			if err != nil {
				t.Fatal(err)
			}

			assertNoBackupDirs(t, f.root)

			if !maps.Equal(f.lock.Skills, original) {
				t.Error("original lock file was modified")
			}

			wantFiles := maps.Clone(before)
			staged := readStage(t, f.stage)

			for _, result := range tt.results {
				if result.Action != UpdateSkill {
					continue
				}

				name := result.Skill.Name

				for _, dir := range []string{agentsDir, claudeDir} {
					prefix := dir + "/" + name + "/"

					maps.DeleteFunc(wantFiles, func(path, _ string) bool {
						return strings.HasPrefix(path, prefix)
					})

					for path, content := range staged {
						if strings.HasPrefix(path, name+"/") {
							wantFiles[dir+"/"+path] = content
						}
					}

					path := filepath.Join(dir, name)

					checksum, err := skillChecksum(f.root, path)
					if err != nil {
						t.Fatal(err)
					}

					want := f.next.Skills[name].Checksum

					if checksum != want {
						t.Errorf(
							"checksum for %q: got %q, want %q",
							path,
							checksum,
							want,
						)
					}
				}
			}

			gotFiles := readStage(t, f.root)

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

			if !maps.Equal(saved.Skills, f.next.Skills) {
				t.Errorf("got lock %+v, want %+v", saved, f.next)
			}
		})
	}
}

func TestApplyUpdateErrors(t *testing.T) {
	reviewCode := Skill{
		Name:     "review-code",
		Category: "git",
		TreeSHA:  "bbb",
	}

	writeADR := Skill{
		Name:     "write-adr",
		Category: "docs",
		TreeSHA:  "ddd",
	}

	updateAvailable := SkillState{
		Agents:          Installed,
		Claude:          Installed,
		UpdateAvailable: true,
	}

	updateReview := UpdateResult{
		Skill:  reviewCode,
		Before: updateAvailable,
		Action: UpdateSkill,
	}

	updateADR := UpdateResult{
		Skill:  writeADR,
		Before: updateAvailable,
		Action: UpdateSkill,
	}

	tests := []struct {
		name    string
		results []UpdateResult
		change  func(*applyUpdateFixture) error
		cancel  bool
		wantErr string
		wantIs  error
	}{
		{
			name:    "canceled context",
			results: []UpdateResult{updateReview},
			cancel:  true,
			wantIs:  context.Canceled,
		},
		{
			name:    "missing original lock entry",
			results: []UpdateResult{updateReview},
			change: func(f *applyUpdateFixture) error {
				delete(f.lock.Skills, reviewCode.Name)
				return nil
			},
			wantErr: `skill "review-code" is not installed`,
		},
		{
			name:    "missing updated lock entry",
			results: []UpdateResult{updateReview},
			change: func(f *applyUpdateFixture) error {
				delete(f.next.Skills, reviewCode.Name)
				return nil
			},
			wantErr: `missing updated lock entry for skill "review-code"`,
		},
		{
			name:    "agents installation changed after planning",
			results: []UpdateResult{updateReview},
			change: func(f *applyUpdateFixture) error {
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
			results: []UpdateResult{updateReview},
			change: func(f *applyUpdateFixture) error {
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
			results: []UpdateResult{updateReview},
			change: func(f *applyUpdateFixture) error {
				return f.root.RemoveAll(".claude/skills/review-code")
			},
			wantErr: `backing up "review-code"`,
			wantIs:  os.ErrNotExist,
		},
		{
			name:    "missing staged skill",
			results: []UpdateResult{updateReview},
			change: func(f *applyUpdateFixture) error {
				return f.stage.RemoveAll(reviewCode.Name)
			},
			wantErr: `updating "review-code"`,
			wantIs:  os.ErrNotExist,
		},
		{
			name: "missing destination created after planning",
			results: []UpdateResult{
				{
					Skill: reviewCode,
					Before: SkillState{
						Agents:          Installed,
						Claude:          Missing,
						UpdateAvailable: true,
					},
					Action: UpdateSkill,
				},
			},
			change: func(f *applyUpdateFixture) error {
				dir := filepath.Join(claudeDir, reviewCode.Name)

				if err := f.root.MkdirAll(dir, 0o750); err != nil {
					return err
				}

				return f.root.WriteFile(
					filepath.Join(dir, "SKILL.md"),
					[]byte("Unexpected local installation\n"),
					0o600,
				)
			},
			wantErr: `updating "review-code"`,
			wantIs:  os.ErrExist,
		},
		{
			name: "reject modified installation in update plan",
			results: []UpdateResult{
				{
					Skill: reviewCode,
					Before: SkillState{
						Agents:          Installed,
						Claude:          Modified,
						UpdateAvailable: true,
					},
					Action: UpdateSkill,
				},
			},
			wantErr: `cannot update skill "review-code"`,
		},
		{
			name: "reject unmanaged installation in update plan",
			results: []UpdateResult{
				{
					Skill: reviewCode,
					Before: SkillState{
						Agents:          Unmanaged,
						Claude:          Installed,
						UpdateAvailable: true,
					},
					Action: UpdateSkill,
				},
			},
			wantErr: `cannot update skill "review-code"`,
		},
		{
			name:    "second skill backup fails",
			results: []UpdateResult{updateReview, updateADR},
			change: func(f *applyUpdateFixture) error {
				return f.root.WriteFile(
					".claude/skills/write-adr/SKILL.md",
					[]byte("Local changes\n"),
					0o600,
				)
			},
			wantErr: "has been modified",
		},
		{
			name:    "second skill copy fails",
			results: []UpdateResult{updateReview, updateADR},
			change: func(f *applyUpdateFixture) error {
				return f.stage.RemoveAll(writeADR.Name)
			},
			wantErr: `updating "write-adr"`,
			wantIs:  os.ErrNotExist,
		},
		{
			name:    "lock file failure after multiple updates",
			results: []UpdateResult{updateReview, updateADR},
			change: func(f *applyUpdateFixture) error {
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
			f := setupApplyUpdate(t, tt.results)

			createTestSkill(t, f.root, ".agents/skills/unrelated-skill")

			if tt.change != nil {
				if err := tt.change(f); err != nil {
					t.Fatal(err)
				}
			}

			before := readStage(t, f.root)
			original := maps.Clone(f.lock.Skills)

			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()

			if tt.cancel {
				cancel()
			}

			err := applyUpdate(
				ctx,
				f.root,
				f.stage,
				tt.results,
				f.lock,
				f.next,
			)

			if err == nil {
				t.Fatal("expected an update error")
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
