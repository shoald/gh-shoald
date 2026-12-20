package skills

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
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
