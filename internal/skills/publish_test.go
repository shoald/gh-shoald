package skills

import (
	"errors"
	"io/fs"
	"maps"
	"os"
	"strings"
	"testing"
)

func TestPublishSkill(t *testing.T) {
	copyFailure := errors.New("copy failed")

	tests := []struct {
		name    string
		arrival string
		fail    bool
		wantErr error
	}{
		{name: "publish a complete skill"},
		{name: "copy fails", fail: true, wantErr: copyFailure},
		{name: "empty directory appears", arrival: "empty", wantErr: os.ErrExist},
		{name: "directory appears", arrival: "dir", wantErr: os.ErrExist},
		{name: "file appears", arrival: "file", wantErr: os.ErrExist},
		{
			name:    "copy fails after a local installation appears",
			arrival: "dir",
			fail:    true,
			wantErr: copyFailure,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			target := newTestRoot(t)
			const name = "review-code"
			var existing os.FileInfo
			want := make(map[string]string)

			err := publishSkill(target, name, func(dst *os.Root) error {
				assertPathMissing(t, target, name)
				if err := dst.WriteFile("SKILL.md", []byte("new"), 0o600); err != nil {
					t.Fatal(err)
				}
				assertPathMissing(t, target, name)

				switch tt.arrival {
				case "empty", "dir":
					if err := target.Mkdir(name, 0o750); err != nil {
						t.Fatal(err)
					}
					if tt.arrival == "dir" {
						path := name + "/local.md"
						if err := target.WriteFile(path, []byte("mine"), 0o600); err != nil {
							t.Fatal(err)
						}
						want[path] = "mine"
					}
				case "file":
					if err := target.WriteFile(name, []byte("mine"), 0o600); err != nil {
						t.Fatal(err)
					}
					want[name] = "mine"
				}
				if tt.arrival != "" {
					info, err := target.Lstat(name)
					if err != nil {
						t.Fatal(err)
					}
					existing = info
				}
				if tt.fail {
					return copyFailure
				}
				return nil
			})

			if !errors.Is(err, tt.wantErr) {
				t.Fatalf("got %v, want %v", err, tt.wantErr)
			}
			if existing != nil {
				info, err := target.Lstat(name)
				if err != nil || !os.SameFile(existing, info) {
					t.Fatalf("destination was replaced or removed: %v", err)
				}
			} else if err != nil {
				assertPathMissing(t, target, name)
			} else {
				want[name+"/SKILL.md"] = "new"
			}
			if got := readStage(t, target); !maps.Equal(got, want) {
				t.Errorf("got files %v, want %v", got, want)
			}
			entries, err := fs.ReadDir(target.FS(), ".")
			if err != nil {
				t.Fatal(err)
			}
			for _, entry := range entries {
				if strings.HasPrefix(entry.Name(), ".shoald-copy-") {
					t.Errorf("temporary directory remains: %s", entry.Name())
				}
			}
		})
	}
}
