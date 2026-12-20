package skills

import (
	"errors"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func newTestBackup(t *testing.T) *skillBackup {
	t.Helper()

	target := newTestRoot(t)

	const name = "review-code"

	createTestSkill(t, target, name)

	checksum, err := skillChecksum(target, name)
	if err != nil {
		t.Fatal(err)
	}

	backup, err := backupSkill(target, name, checksum)
	if err != nil {
		t.Fatal(err)
	}

	return backup
}

func assertPathMissing(t *testing.T, root *os.Root, path string) {
	t.Helper()

	_, err := root.Lstat(path)
	if !errors.Is(err, os.ErrNotExist) {
		t.Errorf("expected %q to be absent, got %v", path, err)
	}
}

func TestBackupSkill(t *testing.T) {
	tests := []struct {
		name     string
		skill    string
		modified bool
		wantErr  string
	}{
		{
			name:  "successful backup",
			skill: "review-code",
		},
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
			name:    "missing installation",
			skill:   "missing",
			wantErr: "checking skill",
		},
		{
			name:    "installation is a regular file",
			skill:   "regular-file",
			wantErr: "expected a directory",
		},
		{
			name:     "modified installation",
			skill:    "review-code",
			modified: true,
			wantErr:  "has been modified",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			target := newTestRoot(t)

			createTestSkill(t, target, "review-code")
			createTestSkill(t, target, "unrelated-skill")

			err := target.WriteFile("regular-file", []byte("test"), 0o600)
			if err != nil {
				t.Fatal(err)
			}

			checksum, err := skillChecksum(target, "review-code")
			if err != nil {
				t.Fatal(err)
			}

			if tt.modified {
				err := target.WriteFile(
					"review-code/SKILL.md",
					[]byte("Local changes\n"),
					0o600,
				)
				if err != nil {
					t.Fatal(err)
				}
			}

			before := readStage(t, target)

			original, err := target.Lstat("review-code")
			if err != nil {
				t.Fatal(err)
			}

			backup, err := backupSkill(target, tt.skill, checksum)

			if tt.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
					t.Fatalf("expected error %q, got %v", tt.wantErr, err)
				}

				if backup != nil {
					t.Errorf("expected nil backup, got %+v", backup)
				}

				if !maps.Equal(before, readStage(t, target)) {
					t.Error("files changed after a failed backup")
				}

				entries, err := fs.ReadDir(target.FS(), ".")
				if err != nil {
					t.Fatal(err)
				}

				for _, entry := range entries {
					if strings.HasPrefix(entry.Name(), ".shoald-backup-") {
						t.Errorf("unexpected backup directory %q", entry.Name())
					}
				}

				return
			}

			if err != nil {
				t.Fatal(err)
			}

			if backup == nil {
				t.Fatal("expected a backup")
			}

			if backup.target != target {
				t.Error("unexpected backup target")
			}

			if backup.name != tt.skill {
				t.Errorf("got name %q, want %q", backup.name, tt.skill)
			}

			if backup.checksum != checksum {
				t.Errorf("got checksum %q, want %q", backup.checksum, checksum)
			}

			if !strings.HasPrefix(backup.dir, ".shoald-backup-") {
				t.Errorf("unexpected backup directory %q", backup.dir)
			}

			wantPath := filepath.Join(backup.dir, tt.skill)

			if backup.path() != wantPath {
				t.Errorf("got path %q, want %q", backup.path(), wantPath)
			}

			assertPathMissing(t, target, tt.skill)

			info, err := target.Lstat(backup.path())
			if err != nil {
				t.Fatal(err)
			}

			if !os.SameFile(original, info) {
				t.Error("expected the original directory to be renamed")
			}

			got, err := skillChecksum(target, backup.path())
			if err != nil {
				t.Fatal(err)
			}

			if got != checksum {
				t.Errorf("got checksum %q, want %q", got, checksum)
			}

			if runtime.GOOS != "windows" {
				info, err := target.Stat(backup.dir)
				if err != nil {
					t.Fatal(err)
				}

				if got := info.Mode().Perm(); got != 0o700 {
					t.Errorf("got permissions %04o, want 0700", got)
				}
			}

			data, err := target.ReadFile("unrelated-skill/SKILL.md")
			if err != nil {
				t.Fatal(err)
			}

			if string(data) != "Review code\n" {
				t.Error("unrelated skill was modified")
			}
		})
	}
}

func TestSkillBackupVerify(t *testing.T) {
	tests := []struct {
		name    string
		change  func(*skillBackup) error
		wantErr string
	}{
		{
			name: "valid backup",
		},
		{
			name: "modified skill content",
			change: func(b *skillBackup) error {
				return b.target.WriteFile(
					filepath.Join(b.path(), "SKILL.md"),
					[]byte("Modified content\n"),
					0o600,
				)
			},
			wantErr: "has been modified",
		},
		{
			name: "modified nested file",
			change: func(b *skillBackup) error {
				return b.target.WriteFile(
					filepath.Join(b.path(), "references", "example.md"),
					[]byte("Modified example\n"),
					0o600,
				)
			},
			wantErr: "has been modified",
		},
		{
			name: "additional file",
			change: func(b *skillBackup) error {
				return b.target.WriteFile(
					filepath.Join(b.path(), "extra.md"),
					[]byte("Extra content\n"),
					0o600,
				)
			},
			wantErr: "has been modified",
		},
		{
			name: "removed file",
			change: func(b *skillBackup) error {
				return b.target.Remove(
					filepath.Join(b.path(), "SKILL.md"),
				)
			},
			wantErr: "has been modified",
		},
		{
			name: "missing backup directory",
			change: func(b *skillBackup) error {
				return b.target.RemoveAll(b.dir)
			},
			wantErr: "inspecting backup directory",
		},
		{
			name: "missing skill directory",
			change: func(b *skillBackup) error {
				return b.target.RemoveAll(b.path())
			},
			wantErr: "checking backup for skill",
		},
		{
			name: "backup directory replaced with a regular file",
			change: func(b *skillBackup) error {
				if err := b.target.RemoveAll(b.dir); err != nil {
					return err
				}

				return b.target.WriteFile(
					b.dir,
					[]byte("test"),
					0o600,
				)
			},
			wantErr: "expected a directory",
		},
		{
			name: "backup directory replaced with a symlink",
			change: func(b *skillBackup) error {
				if err := b.target.Rename(b.dir, "moved"); err != nil {
					return err
				}

				return b.target.Symlink("moved", b.dir)
			},
			wantErr: "expected a directory",
		},
		{
			name: "symlink inside backup",
			change: func(b *skillBackup) error {
				return b.target.Symlink(
					"SKILL.md",
					filepath.Join(b.path(), "link"),
				)
			},
			wantErr: "unsupported file type",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			backup := newTestBackup(t)

			if tt.change != nil {
				if err := tt.change(backup); err != nil {
					t.Fatal(err)
				}
			}

			err := backup.verify()

			if tt.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
					t.Fatalf("expected error %q, got %v", tt.wantErr, err)
				}
				return
			}

			if err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestSkillBackupRestore(t *testing.T) {
	tests := []struct {
		name    string
		setup   func(*testing.T, *skillBackup)
		wantErr string
		exists  bool
	}{
		{
			name: "successful restore",
		},
		{
			name: "existing destination directory",
			setup: func(t *testing.T, b *skillBackup) {
				t.Helper()

				createTestSkill(t, b.target, b.name)

				err := b.target.WriteFile(
					filepath.Join(b.name, "SKILL.md"),
					[]byte("New installation\n"),
					0o600,
				)
				if err != nil {
					t.Fatal(err)
				}
			},
			wantErr: "cannot restore skill",
			exists:  true,
		},
		{
			name: "existing destination file",
			setup: func(t *testing.T, b *skillBackup) {
				t.Helper()

				err := b.target.WriteFile(
					b.name,
					[]byte("Existing file\n"),
					0o600,
				)
				if err != nil {
					t.Fatal(err)
				}
			},
			wantErr: "cannot restore skill",
			exists:  true,
		},
		{
			name: "modified backup",
			setup: func(t *testing.T, b *skillBackup) {
				t.Helper()

				err := b.target.WriteFile(
					filepath.Join(b.path(), "SKILL.md"),
					[]byte("Modified backup\n"),
					0o600,
				)
				if err != nil {
					t.Fatal(err)
				}
			},
			wantErr: "has been modified",
		},
		{
			name: "missing backup directory",
			setup: func(t *testing.T, b *skillBackup) {
				t.Helper()

				if err := b.target.RemoveAll(b.dir); err != nil {
					t.Fatal(err)
				}
			},
			wantErr: "inspecting backup directory",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			backup := newTestBackup(t)

			createTestSkill(t, backup.target, "unrelated-skill")

			if tt.setup != nil {
				tt.setup(t, backup)
			}

			before := readStage(t, backup.target)

			err := backup.restore()

			if tt.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
					t.Fatalf("expected error %q, got %v", tt.wantErr, err)
				}

				if tt.exists && !errors.Is(err, os.ErrExist) {
					t.Errorf("expected os.ErrExist, got %v", err)
				}

				after := readStage(t, backup.target)

				if !maps.Equal(before, after) {
					t.Errorf("files changed after a failed restore")
				}

				if !tt.exists {
					assertPathMissing(t, backup.target, backup.name)
				}

				return
			}

			if err != nil {
				t.Fatal(err)
			}

			checksum, err := skillChecksum(backup.target, backup.name)
			if err != nil {
				t.Fatal(err)
			}

			if checksum != backup.checksum {
				t.Errorf(
					"got checksum %q, want %q",
					checksum,
					backup.checksum,
				)
			}

			assertPathMissing(t, backup.target, backup.dir)

			data, err := backup.target.ReadFile("unrelated-skill/SKILL.md")
			if err != nil {
				t.Fatal(err)
			}

			if string(data) != "Review code\n" {
				t.Error("unrelated skill was modified")
			}
		})
	}
}

func TestSkillBackupDiscard(t *testing.T) {
	tests := []struct {
		name         string
		setup        func(*testing.T, *skillBackup)
		wantErr      string
		cleanupFails bool
	}{
		{
			name: "successful discard",
		},
		{
			name: "modified backup",
			setup: func(t *testing.T, b *skillBackup) {
				t.Helper()

				err := b.target.WriteFile(
					filepath.Join(b.path(), "SKILL.md"),
					[]byte("Modified backup\n"),
					0o600,
				)
				if err != nil {
					t.Fatal(err)
				}
			},
			wantErr: "has been modified",
		},
		{
			name: "missing backup directory",
			setup: func(t *testing.T, b *skillBackup) {
				t.Helper()

				if err := b.target.RemoveAll(b.dir); err != nil {
					t.Fatal(err)
				}
			},
			wantErr: "inspecting backup directory",
		},
		{
			name: "preserve unrelated files in backup directory",
			setup: func(t *testing.T, b *skillBackup) {
				t.Helper()

				err := b.target.WriteFile(
					filepath.Join(b.dir, "unrelated.txt"),
					[]byte("Keep this file\n"),
					0o600,
				)
				if err != nil {
					t.Fatal(err)
				}
			},
			wantErr:      "removing empty backup directory",
			cleanupFails: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			backup := newTestBackup(t)

			createTestSkill(t, backup.target, backup.name)

			newPath := filepath.Join(backup.name, "SKILL.md")
			newContent := []byte("New installation\n")

			err := backup.target.WriteFile(newPath, newContent, 0o600)
			if err != nil {
				t.Fatal(err)
			}

			if tt.setup != nil {
				tt.setup(t, backup)
			}

			before := readStage(t, backup.target)

			err = backup.discard()

			if tt.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
					t.Fatalf("expected error %q, got %v", tt.wantErr, err)
				}
			} else if err != nil {
				t.Fatal(err)
			}

			data, err := backup.target.ReadFile(newPath)
			if err != nil {
				t.Fatal(err)
			}

			if string(data) != string(newContent) {
				t.Error("new installation was modified")
			}

			switch {
			case tt.cleanupFails:
				assertPathMissing(t, backup.target, backup.path())

				path := filepath.Join(backup.dir, "unrelated.txt")

				data, err := backup.target.ReadFile(path)
				if err != nil {
					t.Fatal(err)
				}

				if string(data) != "Keep this file\n" {
					t.Error("unrelated file was modified")
				}

			case tt.wantErr != "":
				after := readStage(t, backup.target)

				if !maps.Equal(before, after) {
					t.Error("files changed after a failed verification")
				}

			default:
				assertPathMissing(t, backup.target, backup.dir)
			}
		})
	}
}
