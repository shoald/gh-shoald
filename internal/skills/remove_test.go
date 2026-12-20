package skills

import (
	"fmt"
	"maps"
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
