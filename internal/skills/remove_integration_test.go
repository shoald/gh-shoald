package skills

import (
	"context"
	"errors"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestRemove(t *testing.T) {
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

	removePR := RemoveResult{
		Skill:  createPR,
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
		installed   []updateInstallation
		selection   Selection
		unmanaged   bool
		want        []RemoveResult
		wantMissing []string
	}{
		{
			name:      "no installed skills",
			selection: Selection{All: true},
			wantMissing: []string{
				".agents",
				".claude",
				lockFilePath,
			},
		},
		{
			name: "remove by name",
			installed: []updateInstallation{
				{reviewCode, Installed, Installed},
				{writeADR, Installed, Installed},
			},
			selection: Selection{Name: "review-code"},
			want:      []RemoveResult{removeReview},
		},
		{
			name: "remove by category",
			installed: []updateInstallation{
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
			name: "remove all installed skills",
			installed: []updateInstallation{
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
			name: "remove the last installed skill",
			installed: []updateInstallation{
				{reviewCode, Installed, Installed},
			},
			selection: Selection{Name: "review-code"},
			want:      []RemoveResult{removeReview},
		},
		{
			name: "remove an installation missing from agents",
			installed: []updateInstallation{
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
			wantMissing: []string{".agents"},
		},
		{
			name: "remove an installation missing from Claude",
			installed: []updateInstallation{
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
			wantMissing: []string{".claude"},
		},
		{
			name: "remove a stale lock entry",
			installed: []updateInstallation{
				{createPR, Missing, Missing},
			},
			selection:   Selection{All: true},
			want:        []RemoveResult{removeStale},
			wantMissing: []string{".agents", ".claude"},
		},
		{
			name: "preserve a modified installation",
			installed: []updateInstallation{
				{writeADR, Modified, Installed},
			},
			selection: Selection{All: true},
			want:      []RemoveResult{skipModified},
		},
		{
			name: "preserve a modified installation with a missing copy",
			installed: []updateInstallation{
				{reviewCode, Missing, Modified},
			},
			selection: Selection{All: true},
			want: []RemoveResult{
				{
					Skill: reviewCode,
					Before: SkillState{
						Agents: Missing,
						Claude: Modified,
					},
					Action: RemoveSkipModified,
				},
			},
			wantMissing: []string{".agents"},
		},
		{
			name: "preserve unmanaged skills",
			installed: []updateInstallation{
				{reviewCode, Installed, Installed},
			},
			selection: Selection{All: true},
			unmanaged: true,
			want:      []RemoveResult{removeReview},
		},
		{
			name:      "repository contains only unmanaged skills",
			selection: Selection{All: true},
			unmanaged: true,
			wantMissing: []string{
				lockFilePath,
			},
		},
		{
			name: "remove and skip skills in the same operation",
			installed: []updateInstallation{
				{reviewCode, Installed, Installed},
				{writeADR, Modified, Installed},
				{createPR, Missing, Missing},
			},
			selection: Selection{All: true},
			unmanaged: true,
			want: []RemoveResult{
				skipModified,
				removeStale,
				removeReview,
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			root := newTestRoot(t)

			lock := setupUpdateInstallations(t, root, tt.installed)

			if tt.unmanaged {
				for _, dir := range []string{agentsDir, claudeDir} {
					path := filepath.Join(dir, "unrelated-skill")
					createTestSkill(t, root, path)
				}
			}

			before := readStage(t, root)

			got, err := Remove(t.Context(), root, tt.selection)
			if err != nil {
				t.Fatal(err)
			}

			if !slices.Equal(got, tt.want) {
				t.Fatalf("got %+v, want %+v", got, tt.want)
			}

			assertNoBackupDirs(t, root)
			assertNoStagingDir(t, root)

			for _, path := range tt.wantMissing {
				assertPathMissing(t, root, path)
			}

			wantFiles := maps.Clone(before)
			wantSkills := maps.Clone(lock.Skills)

			for _, result := range tt.want {
				if result.Action == RemoveSkipModified {
					continue
				}

				name := result.Skill.Name

				delete(wantSkills, name)

				for _, dir := range []string{agentsDir, claudeDir} {
					path := filepath.Join(dir, name)
					assertPathMissing(t, root, path)

					prefix := dir + "/" + name + "/"

					maps.DeleteFunc(wantFiles, func(path, _ string) bool {
						return strings.HasPrefix(path, prefix)
					})
				}
			}

			gotFiles := readStage(t, root)

			if maps.Equal(lock.Skills, wantSkills) {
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

			saved, err := loadLockFile(root)
			if err != nil {
				t.Fatal(err)
			}

			if saved.Version != lock.Version {
				t.Errorf(
					"got version %d, want %d",
					saved.Version,
					lock.Version,
				)
			}

			if !maps.Equal(saved.Skills, wantSkills) {
				t.Errorf(
					"got lock entries %+v, want %+v",
					saved.Skills,
					wantSkills,
				)
			}
		})
	}
}

func TestRemoveErrors(t *testing.T) {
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

	invalidSkill := Skill{
		Name:     "nested/invalid",
		Category: "git",
		TreeSHA:  "ccc",
	}

	installed := []updateInstallation{
		{reviewCode, Installed, Installed},
	}

	tests := []struct {
		name      string
		installed []updateInstallation
		selection Selection
		setup     func(*os.Root) error
		cancel    bool
		wantErr   string
		wantIs    error
	}{
		{
			name:      "canceled context",
			installed: installed,
			selection: Selection{All: true},
			cancel:    true,
			wantIs:    context.Canceled,
		},
		{
			name:      "empty selection",
			installed: installed,
			wantErr:   "specify exactly one",
		},
		{
			name:      "conflicting selection",
			installed: installed,
			selection: Selection{
				Name: "review-code",
				All:  true,
			},
			wantErr: "specify exactly one",
		},
		{
			name:      "skill is not installed",
			installed: installed,
			selection: Selection{Name: "unknown"},
			wantErr:   `skill "unknown" is not installed`,
		},
		{
			name:      "category has no installed skills",
			installed: installed,
			selection: Selection{Category: "docs"},
			wantErr:   `no installed skills in category "docs"`,
		},
		{
			name:      "remove by name without a lock file",
			selection: Selection{Name: "review-code"},
			wantErr:   `skill "review-code" is not installed`,
		},
		{
			name:      "remove an unmanaged skill by name",
			selection: Selection{Name: "unrelated-skill"},
			wantErr:   `skill "unrelated-skill" is not installed`,
		},
		{
			name:      "invalid lock file",
			installed: installed,
			selection: Selection{All: true},
			setup: func(root *os.Root) error {
				return root.WriteFile(
					lockFilePath,
					[]byte("invalid JSON"),
					0o600,
				)
			},
			wantErr: "parsing lock file",
		},
		{
			name:      "unsupported lock file version",
			installed: installed,
			selection: Selection{All: true},
			setup: func(root *os.Root) error {
				data := []byte(`{"version":999,"skills":{}}`)

				return root.WriteFile(lockFilePath, data, 0o600)
			},
			wantErr: "unsupported lock file version",
		},
		{
			name:      "installation is a regular file",
			installed: installed,
			selection: Selection{All: true},
			setup: func(root *os.Root) error {
				path := filepath.Join(claudeDir, reviewCode.Name)

				if err := root.RemoveAll(path); err != nil {
					return err
				}

				return root.WriteFile(path, []byte("test"), 0o600)
			},
			wantErr: `inspecting skill "review-code"`,
		},
		{
			name: "a later inspection failure preserves earlier skills",
			installed: []updateInstallation{
				{writeADR, Installed, Installed},
				{reviewCode, Installed, Installed},
			},
			selection: Selection{All: true},
			setup: func(root *os.Root) error {
				path := filepath.Join(agentsDir, reviewCode.Name)

				if err := root.RemoveAll(path); err != nil {
					return err
				}

				return root.WriteFile(path, []byte("test"), 0o600)
			},
			wantErr: `inspecting skill "review-code"`,
		},
		{
			name: "a later backup failure rolls back earlier removals",
			installed: []updateInstallation{
				{writeADR, Installed, Installed},
				{invalidSkill, Installed, Installed},
			},
			selection: Selection{All: true},
			wantErr:   `invalid skill name "nested/invalid"`,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			root := newTestRoot(t)

			setupUpdateInstallations(t, root, tt.installed)

			createTestSkill(t, root, ".agents/skills/unrelated-skill")

			if tt.setup != nil {
				if err := tt.setup(root); err != nil {
					t.Fatal(err)
				}
			}

			before := readStage(t, root)

			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()

			if tt.cancel {
				cancel()
			}

			got, err := Remove(ctx, root, tt.selection)

			if err == nil {
				t.Fatal("expected a removal error")
			}

			if tt.wantErr != "" && !strings.Contains(err.Error(), tt.wantErr) {
				t.Errorf("expected error %q, got %v", tt.wantErr, err)
			}

			if tt.wantIs != nil && !errors.Is(err, tt.wantIs) {
				t.Errorf("expected %v, got %v", tt.wantIs, err)
			}

			if got != nil {
				t.Errorf("expected nil results, got %+v", got)
			}

			after := readStage(t, root)

			if !maps.Equal(before, after) {
				t.Errorf(
					"repository files changed: got %v, want %v",
					after,
					before,
				)
			}

			assertNoBackupDirs(t, root)
			assertNoStagingDir(t, root)
		})
	}
}
