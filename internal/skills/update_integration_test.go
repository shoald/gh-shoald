package skills

import (
	"maps"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

type updateInstallation struct {
	skill  Skill
	agents InstallationStatus
	claude InstallationStatus
}

func setupUpdateInstallations(
	t *testing.T,
	root *os.Root,
	installed []updateInstallation,
) *LockFile {
	t.Helper()

	lock := newLockFile()
	original := testLockedSkill(t, newTestRoot(t))

	for _, entry := range installed {
		skill := entry.skill

		lock.Skills[skill.Name] = LockedSkill{
			Category: skill.Category,
			TreeSHA:  skill.TreeSHA,
			Checksum: original.Checksum,
		}

		setupInstallation(
			t,
			root,
			filepath.Join(agentsDir, skill.Name),
			entry.agents,
		)

		setupInstallation(
			t,
			root,
			filepath.Join(claudeDir, skill.Name),
			entry.claude,
		)
	}

	if len(installed) > 0 {
		if err := saveLockFile(root, lock); err != nil {
			t.Fatal(err)
		}
	}

	return lock
}

func TestUpdate(t *testing.T) {
	reviewCode := Skill{
		Name:     "review-code",
		Category: "git",
		TreeSHA:  "aaa",
	}

	updatedReviewCode := reviewCode
	updatedReviewCode.TreeSHA = "bbb"

	writeADR := Skill{
		Name:     "write-adr",
		Category: "docs",
		TreeSHA:  "ccc",
	}

	updatedWriteADR := writeADR
	updatedWriteADR.TreeSHA = "ddd"

	createPR := Skill{
		Name:     "create-pull-request",
		Category: "git",
		TreeSHA:  "eee",
	}

	catalog := &Catalog{
		CommitSHA: "abc",
		Skills:    []Skill{updatedReviewCode, updatedWriteADR},
	}

	entries := []archiveEntry{
		{
			name:    "repo-abc/skills/git/review-code/SKILL.md",
			content: "Updated review code\n",
		},
		{
			name:    "repo-abc/skills/git/review-code/references/new.md",
			content: "New reference\n",
		},
		{
			name:    "repo-abc/skills/docs/write-adr/SKILL.md",
			content: "Updated write ADR\n",
		},
	}

	archive := createTestArchive(t, entries)

	installed := SkillState{
		Agents: Installed,
		Claude: Installed,
	}

	updateAvailable := SkillState{
		Agents:          Installed,
		Claude:          Installed,
		UpdateAvailable: true,
	}

	updateReview := UpdateResult{
		Skill:  updatedReviewCode,
		Before: updateAvailable,
		Action: UpdateSkill,
	}

	updateADR := UpdateResult{
		Skill:  updatedWriteADR,
		Before: updateAvailable,
		Action: UpdateSkill,
	}

	skipRemoved := UpdateResult{
		Skill:  createPR,
		Before: installed,
		Action: UpdateSkipRemoved,
	}

	tests := []struct {
		name         string
		installed    []updateInstallation
		selection    Selection
		want         []UpdateResult
		wantRequests int
	}{
		{
			name:      "no installed skills",
			selection: Selection{All: true},
		},
		{
			name: "update by name",
			installed: []updateInstallation{
				{reviewCode, Installed, Installed},
				{writeADR, Installed, Installed},
			},
			selection:    Selection{Name: "review-code"},
			want:         []UpdateResult{updateReview},
			wantRequests: 1,
		},
		{
			name: "update by category",
			installed: []updateInstallation{
				{reviewCode, Installed, Installed},
				{writeADR, Installed, Installed},
				{createPR, Installed, Installed},
			},
			selection: Selection{Category: "git"},
			want: []UpdateResult{
				skipRemoved,
				updateReview,
			},
			wantRequests: 1,
		},
		{
			name: "update all installed skills",
			installed: []updateInstallation{
				{reviewCode, Installed, Installed},
				{writeADR, Installed, Installed},
			},
			selection: Selection{All: true},
			want: []UpdateResult{
				updateADR,
				updateReview,
			},
			wantRequests: 1,
		},
		{
			name: "already up to date",
			installed: []updateInstallation{
				{updatedReviewCode, Installed, Installed},
			},
			selection: Selection{All: true},
			want: []UpdateResult{
				{
					Skill:  updatedReviewCode,
					Before: installed,
					Action: UpdateSkipCurrent,
				},
			},
		},
		{
			name: "preserve a modified installation",
			installed: []updateInstallation{
				{reviewCode, Modified, Installed},
			},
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
			name: "skip a missing installation without an update",
			installed: []updateInstallation{
				{updatedReviewCode, Installed, Missing},
			},
			selection: Selection{All: true},
			want: []UpdateResult{
				{
					Skill: updatedReviewCode,
					Before: SkillState{
						Agents: Installed,
						Claude: Missing,
					},
					Action: UpdateSkipMissing,
				},
			},
		},
		{
			name: "restore a missing installation during an update",
			installed: []updateInstallation{
				{reviewCode, Installed, Missing},
			},
			selection: Selection{All: true},
			want: []UpdateResult{
				{
					Skill: updatedReviewCode,
					Before: SkillState{
						Agents:          Installed,
						Claude:          Missing,
						UpdateAvailable: true,
					},
					Action: UpdateSkill,
				},
			},
			wantRequests: 1,
		},
		{
			name: "restore both missing installations",
			installed: []updateInstallation{
				{reviewCode, Missing, Missing},
			},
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
			wantRequests: 1,
		},
		{
			name: "preserve a skill removed upstream",
			installed: []updateInstallation{
				{createPR, Installed, Installed},
			},
			selection: Selection{All: true},
			want:      []UpdateResult{skipRemoved},
		},
		{
			name: "update and skip skills in the same operation",
			installed: []updateInstallation{
				{reviewCode, Installed, Installed},
				{writeADR, Installed, Modified},
				{createPR, Installed, Installed},
			},
			selection: Selection{All: true},
			want: []UpdateResult{
				{
					Skill: updatedWriteADR,
					Before: SkillState{
						Agents:          Installed,
						Claude:          Modified,
						UpdateAvailable: true,
					},
					Action: UpdateSkipModified,
				},
				skipRemoved,
				updateReview,
			},
			wantRequests: 1,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			root := newTestRoot(t)

			lock := setupUpdateInstallations(t, root, tt.installed)
			before := readStage(t, root)

			client := newInstallClient(
				t,
				archive,
				http.StatusOK,
				tt.wantRequests,
				nil,
			)

			got, err := Update(
				t.Context(),
				root,
				client,
				catalog,
				tt.selection,
			)
			if err != nil {
				t.Fatal(err)
			}

			if !slices.Equal(got, tt.want) {
				t.Fatalf("got %+v, want %+v", got, tt.want)
			}

			assertNoStagingDir(t, root)
			assertNoBackupDirs(t, root)

			if tt.wantRequests == 0 {
				after := readStage(t, root)

				if !maps.Equal(before, after) {
					t.Error("files changed during a skipped update")
				}

				return
			}

			wantFiles := maps.Clone(before)

			for _, result := range tt.want {
				if result.Action != UpdateSkill {
					continue
				}

				skill := result.Skill
				prefix := "repo-abc/" + skill.Path() + "/"

				for _, dir := range []string{agentsDir, claudeDir} {
					dest := dir + "/" + skill.Name + "/"

					for path := range wantFiles {
						if strings.HasPrefix(path, dest) {
							delete(wantFiles, path)
						}
					}

					for _, entry := range entries {
						path, ok := strings.CutPrefix(entry.name, prefix)
						if !ok {
							continue
						}

						wantFiles[dest+path] = entry.content
					}
				}

				dir := filepath.Join(agentsDir, skill.Name)

				checksum, err := skillChecksum(root, dir)
				if err != nil {
					t.Fatal(err)
				}

				lock.Skills[skill.Name] = LockedSkill{
					Category: skill.Category,
					TreeSHA:  skill.TreeSHA,
					Checksum: checksum,
				}
			}

			gotFiles := readStage(t, root)

			delete(gotFiles, lockFilePath)
			delete(wantFiles, lockFilePath)

			if !maps.Equal(gotFiles, wantFiles) {
				t.Errorf("got files %v, want %v", gotFiles, wantFiles)
			}

			saved, err := loadLockFile(root)
			if err != nil {
				t.Fatal(err)
			}

			if !maps.Equal(saved.Skills, lock.Skills) {
				t.Errorf("got lock %+v, want %+v", saved, lock)
			}
		})
	}
}

func TestUpdateErrors(t *testing.T) {
	reviewCode := Skill{
		Name:     "review-code",
		Category: "git",
		TreeSHA:  "aaa",
	}

	updatedReviewCode := reviewCode
	updatedReviewCode.TreeSHA = "bbb"

	writeADR := Skill{
		Name:     "write-adr",
		Category: "docs",
		TreeSHA:  "ccc",
	}

	updatedWriteADR := writeADR
	updatedWriteADR.TreeSHA = "ddd"

	catalog := &Catalog{
		CommitSHA: "abc",
		Skills:    []Skill{updatedReviewCode, updatedWriteADR},
	}

	archive := createTestArchive(t, []archiveEntry{
		{
			name:    "repo-abc/skills/git/review-code/SKILL.md",
			content: "Updated review code\n",
		},
		{
			name:    "repo-abc/skills/docs/write-adr/SKILL.md",
			content: "Updated write ADR\n",
		},
	})

	incompleteArchive := createTestArchive(t, []archiveEntry{
		{
			name:    "repo-abc/skills/docs/write-adr/SKILL.md",
			content: "Updated write ADR\n",
		},
	})

	installed := []updateInstallation{
		{reviewCode, Installed, Installed},
		{writeADR, Installed, Installed},
	}

	tests := []struct {
		name         string
		selection    Selection
		archive      []byte
		status       int
		setup        func(*os.Root) error
		onRequest    func(*os.Root) error
		wantRequests int
		wantErr      string
	}{
		{
			name:    "invalid selection",
			wantErr: "specify exactly one",
		},
		{
			name:      "skill is not installed",
			selection: Selection{Name: "unknown"},
			wantErr:   `skill "unknown" is not installed`,
		},
		{
			name:      "category has no installed skills",
			selection: Selection{Category: "unknown"},
			wantErr:   "no installed skills in category",
		},
		{
			name:      "invalid lock file",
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
			name:         "download failure",
			selection:    Selection{All: true},
			status:       http.StatusNotFound,
			wantRequests: 1,
			wantErr:      "downloading skills archive",
		},
		{
			name:         "invalid archive",
			selection:    Selection{All: true},
			archive:      []byte("invalid archive"),
			status:       http.StatusOK,
			wantRequests: 1,
			wantErr:      "opening gzip archive",
		},
		{
			name:         "archive is missing a selected skill",
			selection:    Selection{All: true},
			archive:      incompleteArchive,
			status:       http.StatusOK,
			wantRequests: 1,
			wantErr:      `missing SKILL.md for "review-code"`,
		},
		{
			name:      "installation changes during download",
			selection: Selection{Name: "review-code"},
			archive:   archive,
			status:    http.StatusOK,
			onRequest: func(root *os.Root) error {
				return root.WriteFile(
					".claude/skills/review-code/SKILL.md",
					[]byte("Local changes\n"),
					0o600,
				)
			},
			wantRequests: 1,
			wantErr:      "has been modified",
		},
		{
			name:      "a later failure rolls back earlier updates",
			selection: Selection{All: true},
			archive:   archive,
			status:    http.StatusOK,
			onRequest: func(root *os.Root) error {
				return root.WriteFile(
					".agents/skills/review-code/SKILL.md",
					[]byte("Local changes\n"),
					0o600,
				)
			},
			wantRequests: 1,
			wantErr:      "has been modified",
		},
		{
			name:      "lock file failure triggers rollback",
			selection: Selection{All: true},
			archive:   archive,
			status:    http.StatusOK,
			onRequest: func(root *os.Root) error {
				if err := root.Remove(lockFilePath); err != nil {
					return err
				}

				return root.Mkdir(lockFilePath, 0o750)
			},
			wantRequests: 1,
			wantErr:      "replacing lock file",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			root := newTestRoot(t)

			setupUpdateInstallations(t, root, installed)

			if tt.setup != nil {
				if err := tt.setup(root); err != nil {
					t.Fatal(err)
				}
			}

			wantFiles := readStage(t, root)

			var onRequest func()

			if tt.onRequest != nil {
				onRequest = func() {
					if err := tt.onRequest(root); err != nil {
						t.Fatal(err)
					}

					wantFiles = readStage(t, root)
				}
			}

			client := newInstallClient(
				t,
				tt.archive,
				tt.status,
				tt.wantRequests,
				onRequest,
			)

			got, err := Update(
				t.Context(),
				root,
				client,
				catalog,
				tt.selection,
			)

			if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
				t.Fatalf("expected error %q, got %v", tt.wantErr, err)
			}

			if got != nil {
				t.Errorf("expected nil results, got %+v", got)
			}

			assertNoStagingDir(t, root)
			assertNoBackupDirs(t, root)

			gotFiles := readStage(t, root)

			if !maps.Equal(gotFiles, wantFiles) {
				t.Errorf(
					"repository files changed: got %v, want %v",
					gotFiles,
					wantFiles,
				)
			}
		})
	}
}
