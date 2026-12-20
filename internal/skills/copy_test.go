package skills

import (
	"errors"
	"maps"
	"os"
	"runtime"
	"strings"
	"testing"
)

func TestCopyFile(t *testing.T) {
	tests := []struct {
		name     string
		content  string
		mode     os.FileMode
		wantMode os.FileMode
	}{
		{
			name:     "regular file",
			content:  "Review code\n",
			mode:     0o644,
			wantMode: 0o600,
		},
		{
			name:     "empty file",
			content:  "",
			mode:     0o600,
			wantMode: 0o600,
		},
		{
			name:     "binary file",
			content:  "\x00\x01\x02\xff",
			mode:     0o600,
			wantMode: 0o600,
		},
		{
			name:     "executable file",
			content:  "#!/bin/sh\n",
			mode:     0o755,
			wantMode: 0o700,
		},
		{
			name:     "group executable",
			content:  "#!/bin/sh\n",
			mode:     0o654,
			wantMode: 0o700,
		},
		{
			name:     "other executable",
			content:  "#!/bin/sh\n",
			mode:     0o645,
			wantMode: 0o700,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			src := newTestRoot(t)
			dst := newTestRoot(t)

			const path = "example"

			err := src.WriteFile(path, []byte(tt.content), 0o600)
			if err != nil {
				t.Fatal(err)
			}

			if runtime.GOOS != "windows" {
				if err := src.Chmod(path, tt.mode); err != nil {
					t.Fatal(err)
				}
			}

			if err := copyFile(src, dst, path); err != nil {
				t.Fatal(err)
			}

			data, err := dst.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}

			if string(data) != tt.content {
				t.Errorf("got %q, want %q", data, tt.content)
			}

			if runtime.GOOS != "windows" {
				info, err := dst.Stat(path)
				if err != nil {
					t.Fatal(err)
				}

				if got := info.Mode().Perm(); got != tt.wantMode {
					t.Errorf("got %04o, want %04o", got, tt.wantMode)
				}
			}
		})
	}
}

func TestCopyFileErrors(t *testing.T) {
	tests := []struct {
		name     string
		source   bool
		existing bool
		wantErr  error
	}{
		{
			name:    "missing source file",
			wantErr: os.ErrNotExist,
		},
		{
			name:     "existing destination file",
			source:   true,
			existing: true,
			wantErr:  os.ErrExist,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			src := newTestRoot(t)
			dst := newTestRoot(t)

			const path = "SKILL.md"

			if tt.source {
				data := []byte("New content\n")
				if err := src.WriteFile(path, data, 0o600); err != nil {
					t.Fatal(err)
				}
			}

			if tt.existing {
				data := []byte("Existing content\n")
				if err := dst.WriteFile(path, data, 0o600); err != nil {
					t.Fatal(err)
				}
			}

			before := readStage(t, dst)

			err := copyFile(src, dst, path)
			if !errors.Is(err, tt.wantErr) {
				t.Fatalf("got error %v, want %v", err, tt.wantErr)
			}

			after := readStage(t, dst)

			if !maps.Equal(before, after) {
				t.Errorf("destination files changed: got %v, want %v",
					after, before)
			}
		})
	}
}

func TestCopySkill(t *testing.T) {
	tests := []struct {
		name  string
		setup func(*testing.T, *os.Root)
	}{
		{
			name: "single file",
			setup: func(t *testing.T, stage *os.Root) {
				t.Helper()

				if err := stage.Mkdir("review-code", 0o750); err != nil {
					t.Fatal(err)
				}

				err := stage.WriteFile(
					"review-code/SKILL.md",
					[]byte("Review code\n"),
					0o600,
				)
				if err != nil {
					t.Fatal(err)
				}
			},
		},
		{
			name: "nested directories",
			setup: func(t *testing.T, stage *os.Root) {
				t.Helper()

				createTestSkill(t, stage, "review-code")
			},
		},
		{
			name: "deeply nested directories",
			setup: func(t *testing.T, stage *os.Root) {
				t.Helper()

				createTestSkill(t, stage, "review-code")

				dir := "review-code/references/examples/go"

				if err := stage.MkdirAll(dir, 0o750); err != nil {
					t.Fatal(err)
				}

				err := stage.WriteFile(
					dir+"/example.md",
					[]byte("Go example\n"),
					0o600,
				)
				if err != nil {
					t.Fatal(err)
				}
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			stage := newTestRoot(t)
			agents := newTestRoot(t)
			claude := newTestRoot(t)

			tt.setup(t, stage)

			const name = "review-code"

			want := readStage(t, stage)

			for _, target := range []*os.Root{agents, claude} {
				if err := copySkill(stage, target, name); err != nil {
					t.Fatal(err)
				}

				got := readStage(t, target)

				if !maps.Equal(got, want) {
					t.Errorf("got %v, want %v", got, want)
				}
			}

			err := agents.WriteFile(
				"review-code/SKILL.md",
				[]byte("Modified content\n"),
				0o600,
			)
			if err != nil {
				t.Fatal(err)
			}

			if !maps.Equal(readStage(t, stage), want) {
				t.Error("modifying the agents copy changed the source")
			}

			if !maps.Equal(readStage(t, claude), want) {
				t.Error("modifying the agents copy changed the Claude copy")
			}
		})
	}
}

func TestCopySkillErrors(t *testing.T) {
	tests := []struct {
		name     string
		skill    string
		setup    func(*testing.T, *os.Root, *os.Root)
		wantErr  string
		existing bool
	}{
		{
			name:    "empty skill name",
			skill:   "",
			wantErr: "invalid skill name",
		},
		{
			name:    "current directory",
			skill:   ".",
			wantErr: "invalid skill name",
		},
		{
			name:    "parent directory",
			skill:   "..",
			wantErr: "invalid skill name",
		},
		{
			name:    "path traversal",
			skill:   "../review-code",
			wantErr: "invalid skill name",
		},
		{
			name:    "nested skill name",
			skill:   "git/review-code",
			wantErr: "invalid skill name",
		},
		{
			name:    "missing source directory",
			skill:   "review-code",
			wantErr: "inspecting staged skill",
		},
		{
			name:  "source is a regular file",
			skill: "review-code",
			setup: func(t *testing.T, stage, target *os.Root) {
				t.Helper()

				err := stage.WriteFile(
					"review-code",
					[]byte("test"),
					0o600,
				)
				if err != nil {
					t.Fatal(err)
				}
			},
			wantErr: "expected a directory",
		},
		{
			name:  "source is a symlink",
			skill: "review-code",
			setup: func(t *testing.T, stage, target *os.Root) {
				t.Helper()

				createTestSkill(t, stage, "source")

				if err := stage.Symlink("source", "review-code"); err != nil {
					t.Fatal(err)
				}
			},
			wantErr: "expected a directory",
		},
		{
			name:  "existing destination directory",
			skill: "review-code",
			setup: func(t *testing.T, stage, target *os.Root) {
				t.Helper()

				createTestSkill(t, stage, "review-code")
				createTestSkill(t, target, "review-code")

				err := target.WriteFile(
					"review-code/SKILL.md",
					[]byte("Local changes\n"),
					0o600,
				)
				if err != nil {
					t.Fatal(err)
				}
			},
			wantErr:  "creating skill directory",
			existing: true,
		},
		{
			name:  "existing destination file",
			skill: "review-code",
			setup: func(t *testing.T, stage, target *os.Root) {
				t.Helper()

				createTestSkill(t, stage, "review-code")

				err := target.WriteFile(
					"review-code",
					[]byte("Existing file\n"),
					0o600,
				)
				if err != nil {
					t.Fatal(err)
				}
			},
			wantErr:  "creating skill directory",
			existing: true,
		},
		{
			name:  "remove partial copy after encountering a symlink",
			skill: "review-code",
			setup: func(t *testing.T, stage, target *os.Root) {
				t.Helper()

				createTestSkill(t, stage, "review-code")

				err := stage.Symlink(
					"SKILL.md",
					"review-code/z-link",
				)
				if err != nil {
					t.Fatal(err)
				}
			},
			wantErr: "unsupported file type",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			stage := newTestRoot(t)
			target := newTestRoot(t)

			createTestSkill(t, target, "unrelated-skill")

			if tt.setup != nil {
				tt.setup(t, stage, target)
			}

			before := readStage(t, target)

			err := copySkill(stage, target, tt.skill)
			if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
				t.Fatalf("expected error %q, got %v", tt.wantErr, err)
			}

			after := readStage(t, target)

			if !maps.Equal(before, after) {
				t.Errorf("destination files changed: got %v, want %v",
					after, before)
			}

			if !tt.existing {
				_, err := target.Lstat("review-code")
				if !errors.Is(err, os.ErrNotExist) {
					t.Errorf("expected no remaining skill, got %v", err)
				}
			}
		})
	}
}
