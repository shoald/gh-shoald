package skills

import (
	"fmt"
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
