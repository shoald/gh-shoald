package skills

import (
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestInstallAction(t *testing.T) {
	tests := []struct {
		agents          InstallationStatus
		claude          InstallationStatus
		updateAvailable bool
		want            InstallAction
	}{
		// Without a lock entry.
		{NotInstalled, NotInstalled, false, InstallNew},
		{NotInstalled, Unmanaged, false, SkipUnmanaged},
		{Unmanaged, NotInstalled, false, SkipUnmanaged},
		{Unmanaged, Unmanaged, false, SkipUnmanaged},

		// With a lock entry and no available update.
		{Installed, Installed, false, SkipInstalled},
		{Installed, Modified, false, SkipModified},
		{Installed, Missing, false, RepairMissing},
		{Modified, Installed, false, SkipModified},
		{Modified, Modified, false, SkipModified},
		{Modified, Missing, false, SkipModified},
		{Missing, Installed, false, RepairMissing},
		{Missing, Modified, false, SkipModified},
		{Missing, Missing, false, RepairMissing},

		// With a lock entry and an available update.
		{Installed, Installed, true, SkipInstalled},
		{Installed, Modified, true, SkipModified},
		{Installed, Missing, true, SkipNeedsUpdate},
		{Modified, Installed, true, SkipModified},
		{Modified, Modified, true, SkipModified},
		{Modified, Missing, true, SkipModified},
		{Missing, Installed, true, SkipNeedsUpdate},
		{Missing, Modified, true, SkipModified},
		{Missing, Missing, true, SkipNeedsUpdate},
	}

	for _, tt := range tests {
		name := fmt.Sprintf(
			"%s/%s/update=%t",
			tt.agents,
			tt.claude,
			tt.updateAvailable,
		)

		t.Run(name, func(t *testing.T) {
			state := SkillState{
				Agents:          tt.agents,
				Claude:          tt.claude,
				UpdateAvailable: tt.updateAvailable,
			}

			got := installAction(state)

			if got != tt.want {
				t.Errorf("got %q, want %q", got, tt.want)
			}
		})
	}
}

func TestPlanInstall(t *testing.T) {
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

	tests := []struct {
		name     string
		selected []Skill
		managed  bool
		agents   InstallationStatus
		claude   InstallationStatus
		want     []InstallResult
	}{
		{
			name:   "empty selection",
			agents: NotInstalled,
			claude: NotInstalled,
		},
		{
			name:     "new installation",
			selected: []Skill{reviewCode},
			agents:   NotInstalled,
			claude:   NotInstalled,
			want: []InstallResult{
				{
					Skill: reviewCode,
					Before: SkillState{
						Agents: NotInstalled,
						Claude: NotInstalled,
					},
					Action: InstallNew,
				},
			},
		},
		{
			name:     "already installed",
			selected: []Skill{reviewCode},
			managed:  true,
			agents:   Installed,
			claude:   Installed,
			want: []InstallResult{
				{
					Skill: reviewCode,
					Before: SkillState{
						Agents: Installed,
						Claude: Installed,
					},
					Action: SkipInstalled,
				},
			},
		},
		{
			name:     "update available",
			selected: []Skill{updatedReviewCode},
			managed:  true,
			agents:   Installed,
			claude:   Installed,
			want: []InstallResult{
				{
					Skill: updatedReviewCode,
					Before: SkillState{
						Agents:          Installed,
						Claude:          Installed,
						UpdateAvailable: true,
					},
					Action: SkipInstalled,
				},
			},
		},
		{
			name:     "missing installation",
			selected: []Skill{reviewCode},
			managed:  true,
			agents:   Installed,
			claude:   Missing,
			want: []InstallResult{
				{
					Skill: reviewCode,
					Before: SkillState{
						Agents: Installed,
						Claude: Missing,
					},
					Action: RepairMissing,
				},
			},
		},
		{
			name:     "missing installation with available update",
			selected: []Skill{updatedReviewCode},
			managed:  true,
			agents:   Missing,
			claude:   Installed,
			want: []InstallResult{
				{
					Skill: updatedReviewCode,
					Before: SkillState{
						Agents:          Missing,
						Claude:          Installed,
						UpdateAvailable: true,
					},
					Action: SkipNeedsUpdate,
				},
			},
		},
		{
			name:     "modified installation",
			selected: []Skill{reviewCode},
			managed:  true,
			agents:   Modified,
			claude:   Missing,
			want: []InstallResult{
				{
					Skill: reviewCode,
					Before: SkillState{
						Agents: Modified,
						Claude: Missing,
					},
					Action: SkipModified,
				},
			},
		},
		{
			name:     "unmanaged installation",
			selected: []Skill{reviewCode},
			agents:   NotInstalled,
			claude:   Unmanaged,
			want: []InstallResult{
				{
					Skill: reviewCode,
					Before: SkillState{
						Agents: NotInstalled,
						Claude: Unmanaged,
					},
					Action: SkipUnmanaged,
				},
			},
		},
		{
			name:     "preserve selection order and skip conflicts",
			selected: []Skill{reviewCode, writeADR},
			managed:  true,
			agents:   Modified,
			claude:   Installed,
			want: []InstallResult{
				{
					Skill: reviewCode,
					Before: SkillState{
						Agents: Modified,
						Claude: Installed,
					},
					Action: SkipModified,
				},
				{
					Skill: writeADR,
					Before: SkillState{
						Agents: NotInstalled,
						Claude: NotInstalled,
					},
					Action: InstallNew,
				},
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			root := newTestRoot(t)
			lock := newLockFile()

			if tt.managed {
				lock.Skills[reviewCode.Name] = testLockedSkill(t, root)
			}

			agentsPath := filepath.Join(agentsDir, reviewCode.Name)
			claudePath := filepath.Join(claudeDir, reviewCode.Name)

			setupInstallation(t, root, agentsPath, tt.agents)
			setupInstallation(t, root, claudePath, tt.claude)

			got, err := planInstall(root, tt.selected, lock)
			if err != nil {
				t.Fatal(err)
			}

			if !slices.Equal(got, tt.want) {
				t.Errorf("got %+v, want %+v", got, tt.want)
			}
		})
	}
}

func TestPlanInstallErrors(t *testing.T) {
	selected := []Skill{
		{
			Name:     "write-adr",
			Category: "docs",
			TreeSHA:  "bbb",
		},
		{
			Name:     "review-code",
			Category: "git",
			TreeSHA:  "aaa",
		},
	}

	tests := []struct {
		name string
		dir  string
	}{
		{
			name: "invalid agents installation directory",
			dir:  agentsDir,
		},
		{
			name: "invalid claude installation directory",
			dir:  claudeDir,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			root := newTestRoot(t)
			lock := newLockFile()

			lock.Skills["review-code"] = testLockedSkill(t, root)

			if err := root.MkdirAll(tt.dir, 0o750); err != nil {
				t.Fatal(err)
			}

			path := filepath.Join(tt.dir, "review-code")

			if err := root.WriteFile(path, []byte("test"), 0o600); err != nil {
				t.Fatal(err)
			}

			got, err := planInstall(root, selected, lock)

			wantErr := `inspecting skill "review-code"`

			if err == nil || !strings.Contains(err.Error(), wantErr) {
				t.Fatalf("expected %q, got %v", wantErr, err)
			}

			if got != nil {
				t.Errorf("expected no partial plan, got %+v", got)
			}
		})
	}
}
