package skills

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
)

func newTestRoot(t *testing.T) *os.Root {
	t.Helper()

	root, err := os.OpenRoot(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		if err := root.Close(); err != nil {
			t.Error(err)
		}
	})

	return root
}

func TestLoadLockFile(t *testing.T) {
	tests := []struct {
		name    string
		content string
		want    *LockFile
		wantErr string
	}{
		{
			name: "missing lock file",
			want: newLockFile(),
		},
		{
			name:    "empty skills map",
			content: `{"version":1,"skills":{}}`,
			want:    newLockFile(),
		},
		{
			name: "valid lock file",
			content: `{
				"version": 1,
				"skills": {
					"review-code": {
						"category": "git",
						"tree_sha": "aaa",
						"checksum": "bbb"
					}
				}
			}`,
			want: &LockFile{
				Version: 1,
				Skills: map[string]LockedSkill{
					"review-code": {
						Category: "git",
						TreeSHA:  "aaa",
						Checksum: "bbb",
					},
				},
			},
		},
		{
			name:    "invalid JSON",
			content: `{"version":`,
			wantErr: "parsing lock file",
		},
		{
			name:    "unsupported version",
			content: `{"version":99,"skills":{}}`,
			wantErr: "unsupported lock file version",
		},
		{
			name:    "missing skills map",
			content: `{"version":1}`,
			wantErr: "missing the skills map",
		},
		{
			name:    "null skills map",
			content: `{"version":1,"skills":null}`,
			wantErr: "missing the skills map",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			root := newTestRoot(t)

			if tt.content != "" {
				dir := filepath.Dir(lockFilePath)
				if err := root.MkdirAll(dir, 0o750); err != nil {
					t.Fatal(err)
				}

				data := []byte(tt.content)
				if err := root.WriteFile(lockFilePath, data, 0o600); err != nil {
					t.Fatal(err)
				}
			}

			got, err := loadLockFile(root)

			if tt.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
					t.Fatalf("got error %v, want %q", err, tt.wantErr)
				}
				return
			}

			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}

			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("got %+v, want %+v", got, tt.want)
			}

			if tt.content == "" {
				_, err := root.Stat(lockFilePath)
				if !errors.Is(err, os.ErrNotExist) {
					t.Errorf("expected lock file to remain absent, got %v", err)
				}
			}
		})
	}
}

func TestSaveLockFile(t *testing.T) {
	root := newTestRoot(t)

	lock := newLockFile()
	lock.Skills["review-code"] = LockedSkill{
		Category: "git",
		TreeSHA:  "aaa",
		Checksum: "bbb",
	}

	if err := saveLockFile(root, lock); err != nil {
		t.Fatalf("saving lock file: %v", err)
	}

	got, err := loadLockFile(root)
	if err != nil {
		t.Fatalf("loading lock file: %v", err)
	}

	if !reflect.DeepEqual(got, lock) {
		t.Errorf("got %+v, want %+v", got, lock)
	}

	lock.Skills["review-code"] = LockedSkill{
		Category: "git",
		TreeSHA:  "ccc",
		Checksum: "ddd",
	}

	if err := saveLockFile(root, lock); err != nil {
		t.Fatalf("updating lock file: %v", err)
	}

	got, err = loadLockFile(root)
	if err != nil {
		t.Fatalf("loading updated lock file: %v", err)
	}

	if !reflect.DeepEqual(got, lock) {
		t.Errorf("got %+v, want %+v", got, lock)
	}
}

func TestSaveLockFileFailure(t *testing.T) {
	root := newTestRoot(t)

	if err := root.MkdirAll(lockFilePath, 0o750); err != nil {
		t.Fatal(err)
	}

	err := saveLockFile(root, newLockFile())
	if err == nil || !strings.Contains(err.Error(), "replacing lock file") {
		t.Fatalf("expected rename error, got %v", err)
	}

	entries, err := fs.ReadDir(root.FS(), ".shoald")
	if err != nil {
		t.Fatal(err)
	}

	for _, entry := range entries {
		if strings.HasPrefix(entry.Name(), "skills.lock.json.tmp-") {
			t.Errorf("temporary file was not removed: %s", entry.Name())
		}
	}
}

func TestLockFileSelect(t *testing.T) {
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

	all := []Skill{reviewCode, writeADR, createPR}

	tests := []struct {
		name      string
		installed []Skill
		selection Selection
		want      []Skill
		wantErr   string
	}{
		{
			name:      "select by name",
			installed: all,
			selection: Selection{Name: "review-code"},
			want:      []Skill{reviewCode},
		},
		{
			name:      "select category with one skill",
			installed: all,
			selection: Selection{Category: "docs"},
			want:      []Skill{writeADR},
		},
		{
			name:      "select category and sort by name",
			installed: all,
			selection: Selection{Category: "git"},
			want:      []Skill{createPR, reviewCode},
		},
		{
			name:      "select all and sort by category and name",
			installed: all,
			selection: Selection{All: true},
			want:      []Skill{writeADR, createPR, reviewCode},
		},
		{
			name:      "select all with a single installed skill",
			installed: []Skill{reviewCode},
			selection: Selection{All: true},
			want:      []Skill{reviewCode},
		},
		{
			name:      "skill is not installed",
			installed: all,
			selection: Selection{Name: "unknown"},
			wantErr:   `skill "unknown" is not installed`,
		},
		{
			name:      "category has no installed skills",
			installed: all,
			selection: Selection{Category: "unknown"},
			wantErr:   `no installed skills in category "unknown"`,
		},
		{
			name:      "empty selection",
			installed: all,
			wantErr:   "specify exactly one",
		},
		{
			name:      "conflicting selection",
			installed: all,
			selection: Selection{
				Name: "review-code",
				All:  true,
			},
			wantErr: "specify exactly one",
		},
		{
			name:      "select all from empty lock file",
			selection: Selection{All: true},
		},
		{
			name:      "select skill from empty lock file",
			selection: Selection{Name: "review-code"},
			wantErr:   `skill "review-code" is not installed`,
		},
		{
			name:      "select category from empty lock file",
			selection: Selection{Category: "git"},
			wantErr:   `no installed skills in category "git"`,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			lock := newLockFile()

			for _, skill := range tt.installed {
				lock.Skills[skill.Name] = LockedSkill{
					Category: skill.Category,
					TreeSHA:  skill.TreeSHA,
					Checksum: "checksum-" + skill.Name,
				}
			}

			got, err := lock.Select(tt.selection)

			if tt.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
					t.Fatalf("got error %v, want %q", err, tt.wantErr)
				}
				return
			}

			if err != nil {
				t.Fatal(err)
			}

			if !slices.Equal(got, tt.want) {
				t.Errorf("got %+v, want %+v", got, tt.want)
			}
		})
	}
}
