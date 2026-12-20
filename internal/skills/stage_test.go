package skills

import (
	"errors"
	"io/fs"
	"maps"
	"os"
	"runtime"
	"strings"
	"testing"
)

func TestWithStagingDir(t *testing.T) {
	errCallback := errors.New("callback failed")

	tests := []struct {
		name        string
		createFiles bool
		callbackErr error
	}{
		{
			name: "empty staging directory",
		},
		{
			name:        "successful operation",
			createFiles: true,
		},
		{
			name:        "callback error",
			callbackErr: errCallback,
		},
		{
			name:        "callback error after creating files",
			createFiles: true,
			callbackErr: errCallback,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			root := newTestRoot(t)

			createTestSkill(t, root, ".shoald-skills-existing")
			before := readStage(t, root)

			var stageRoot *os.Root
			calls := 0

			err := withStagingDir(root, func(stage *os.Root) error {
				calls++
				stageRoot = stage

				entries, err := fs.ReadDir(stage.FS(), ".")
				if err != nil {
					t.Fatal(err)
				}

				if len(entries) != 0 {
					t.Fatalf("expected an empty staging directory")
				}

				if runtime.GOOS != "windows" {
					info, err := stage.Stat(".")
					if err != nil {
						t.Fatal(err)
					}

					if got := info.Mode().Perm(); got != 0o700 {
						t.Errorf("got permissions %o, want 700", got)
					}
				}

				if tt.createFiles {
					createTestSkill(t, stage, "review-code")
				}

				return tt.callbackErr
			})

			if !errors.Is(err, tt.callbackErr) {
				t.Fatalf("got error %v, want %v", err, tt.callbackErr)
			}

			if calls != 1 {
				t.Fatalf("callback called %d times, want 1", calls)
			}

			_, err = stageRoot.Stat(".")
			if !errors.Is(err, os.ErrClosed) {
				t.Errorf("expected a closed staging root, got %v", err)
			}

			entries, err := fs.ReadDir(root.FS(), ".")
			if err != nil {
				t.Fatal(err)
			}

			if len(entries) != 1 ||
				entries[0].Name() != ".shoald-skills-existing" {
				t.Errorf("unexpected repository entries: %v", entries)
			}

			after := readStage(t, root)

			if !maps.Equal(before, after) {
				t.Errorf("repository files changed: got %v, want %v",
					after, before)
			}
		})
	}
}

func TestWithStagingDirErrors(t *testing.T) {
	errCallback := errors.New("callback failed")

	tests := []struct {
		name        string
		closeBefore bool
		callbackErr error
		wantErr     string
		wantCalls   int
	}{
		{
			name:        "cannot create staging directory",
			closeBefore: true,
			wantErr:     "creating staging directory",
			wantCalls:   0,
		},
		{
			name:      "cannot remove staging directory",
			wantErr:   "removing staging directory",
			wantCalls: 1,
		},
		{
			name:        "callback and cleanup both fail",
			callbackErr: errCallback,
			wantErr:     "removing staging directory",
			wantCalls:   1,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			root := newTestRoot(t)

			if tt.closeBefore {
				if err := root.Close(); err != nil {
					t.Fatal(err)
				}
			}

			calls := 0

			err := withStagingDir(root, func(stage *os.Root) error {
				calls++

				if err := root.Close(); err != nil {
					t.Fatal(err)
				}

				return tt.callbackErr
			})

			if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
				t.Fatalf("expected error %q, got %v", tt.wantErr, err)
			}

			if !errors.Is(err, os.ErrClosed) {
				t.Errorf("expected closed root error, got %v", err)
			}

			if tt.callbackErr != nil && !errors.Is(err, tt.callbackErr) {
				t.Errorf("callback error was lost: %v", err)
			}

			if calls != tt.wantCalls {
				t.Errorf("callback called %d times, want %d",
					calls, tt.wantCalls)
			}
		})
	}
}
