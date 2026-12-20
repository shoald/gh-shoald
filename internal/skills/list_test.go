package skills

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func setupLockedSkill(t *testing.T, root *os.Root, skill Skill) {
	t.Helper()

	lock := newLockFile()

	locked := testLockedSkill(t, root)
	locked.Category = skill.Category
	locked.TreeSHA = skill.TreeSHA

	lock.Skills[skill.Name] = locked

	if err := saveLockFile(root, lock); err != nil {
		t.Fatal(err)
	}

	createTestSkill(t, root, filepath.Join(agentsDir, skill.Name))
	createTestSkill(t, root, filepath.Join(claudeDir, skill.Name))
}

func TestList(t *testing.T) {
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

	notInstalled := SkillState{
		Agents: NotInstalled,
		Claude: NotInstalled,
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
		name    string
		catalog []Skill
		locked  *Skill
		want    []ListEntry
	}{
		{
			name: "empty catalog and lock file",
		},
		{
			name:    "catalog only",
			catalog: []Skill{reviewCode},
			want: []ListEntry{
				{
					Skill:     reviewCode,
					State:     notInstalled,
					InCatalog: true,
				},
			},
		},
		{
			name:   "skill removed from catalog",
			locked: &reviewCode,
			want: []ListEntry{
				{
					Skill:     reviewCode,
					State:     installed,
					InCatalog: false,
				},
			},
		},
		{
			name:    "matching installation",
			catalog: []Skill{reviewCode},
			locked:  &reviewCode,
			want: []ListEntry{
				{
					Skill:     reviewCode,
					State:     installed,
					InCatalog: true,
				},
			},
		},
		{
			name:    "remote update available",
			catalog: []Skill{updatedReviewCode},
			locked:  &reviewCode,
			want: []ListEntry{
				{
					Skill:     updatedReviewCode,
					State:     updateAvailable,
					InCatalog: true,
				},
			},
		},
		{
			name:    "merge catalog and lock entries",
			catalog: []Skill{writeADR},
			locked:  &reviewCode,
			want: []ListEntry{
				{
					Skill:     writeADR,
					State:     notInstalled,
					InCatalog: true,
				},
				{
					Skill:     reviewCode,
					State:     installed,
					InCatalog: false,
				},
			},
		},
		{
			name:    "sort by category and name",
			catalog: []Skill{reviewCode, createPR, writeADR},
			want: []ListEntry{
				{
					Skill:     writeADR,
					State:     notInstalled,
					InCatalog: true,
				},
				{
					Skill:     createPR,
					State:     notInstalled,
					InCatalog: true,
				},
				{
					Skill:     reviewCode,
					State:     notInstalled,
					InCatalog: true,
				},
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			root := newTestRoot(t)

			if tt.locked != nil {
				setupLockedSkill(t, root, *tt.locked)
			}

			catalog := &Catalog{Skills: tt.catalog}

			got, err := List(root, catalog)
			if err != nil {
				t.Fatal(err)
			}

			if !slices.Equal(got, tt.want) {
				t.Errorf("got %+v, want %+v", got, tt.want)
			}
		})
	}
}

func TestListErrors(t *testing.T) {
	skill := Skill{
		Name:     "review-code",
		Category: "git",
		TreeSHA:  "aaa",
	}

	tests := []struct {
		name    string
		setup   func(*testing.T, *os.Root)
		wantErr string
	}{
		{
			name: "invalid lock file",
			setup: func(t *testing.T, root *os.Root) {
				t.Helper()

				dir := filepath.Dir(lockFilePath)
				if err := root.MkdirAll(dir, 0o750); err != nil {
					t.Fatal(err)
				}

				data := []byte("invalid JSON")
				if err := root.WriteFile(lockFilePath, data, 0o600); err != nil {
					t.Fatal(err)
				}
			},
			wantErr: "parsing lock file",
		},
		{
			name: "invalid installation directory",
			setup: func(t *testing.T, root *os.Root) {
				t.Helper()

				lock := newLockFile()
				lock.Skills[skill.Name] = testLockedSkill(t, root)

				if err := saveLockFile(root, lock); err != nil {
					t.Fatal(err)
				}

				if err := root.MkdirAll(agentsDir, 0o750); err != nil {
					t.Fatal(err)
				}

				path := filepath.Join(agentsDir, skill.Name)
				if err := root.WriteFile(path, []byte("test"), 0o600); err != nil {
					t.Fatal(err)
				}
			},
			wantErr: `inspecting skill "review-code"`,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			root := newTestRoot(t)
			tt.setup(t, root)

			catalog := &Catalog{Skills: []Skill{skill}}

			_, err := List(root, catalog)
			if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
				t.Fatalf("got error %v, want %q", err, tt.wantErr)
			}
		})
	}
}
