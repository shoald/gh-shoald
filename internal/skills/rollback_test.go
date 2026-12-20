package skills

import (
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestWithSkillTransaction(t *testing.T) {
	tests := []struct {
		name           string
		existingAgents bool
		existingClaude bool
		failSave       bool
		wantErr        string
	}{
		{
			name: "successful installation",
		},
		{
			name:           "first copy fails",
			existingAgents: true,
			wantErr:        "creating skill directory",
		},
		{
			name:           "second copy fails",
			existingClaude: true,
			wantErr:        "creating skill directory",
		},
		{
			name:     "saving lock file fails",
			failSave: true,
			wantErr:  "replacing lock file",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			root := newTestRoot(t)
			stage := newTestRoot(t)
			agents := newTestRoot(t)
			claude := newTestRoot(t)

			const name = "review-code"

			createTestSkill(t, stage, name)

			if tt.existingAgents {
				createTestSkill(t, agents, name)
			}

			if tt.existingClaude {
				createTestSkill(t, claude, name)
			}

			if tt.failSave {
				if err := root.MkdirAll(lockFilePath, 0o750); err != nil {
					t.Fatal(err)
				}
			}

			beforeAgents := readStage(t, agents)
			beforeClaude := readStage(t, claude)

			checksum, err := skillChecksum(stage, name)
			if err != nil {
				t.Fatal(err)
			}

			lock := newLockFile()

			err = withSkillTransaction(func(tx *skillTransaction) error {
				if err := tx.copy(stage, agents, name, checksum); err != nil {
					return err
				}

				if err := tx.copy(stage, claude, name, checksum); err != nil {
					return err
				}

				lock.Skills[name] = LockedSkill{
					Category: "git",
					TreeSHA:  "aaa",
					Checksum: checksum,
				}

				return saveLockFile(root, lock)
			})

			if tt.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
					t.Fatalf("expected error %q, got %v", tt.wantErr, err)
				}

				if !maps.Equal(readStage(t, agents), beforeAgents) {
					t.Error("agents installation changed after rollback")
				}

				if !maps.Equal(readStage(t, claude), beforeClaude) {
					t.Error("Claude installation changed after rollback")
				}

				if !tt.existingAgents {
					_, err := agents.Lstat(name)
					if !errors.Is(err, os.ErrNotExist) {
						t.Errorf("agents directory was not removed: %v", err)
					}
				}

				if !tt.existingClaude {
					_, err := claude.Lstat(name)
					if !errors.Is(err, os.ErrNotExist) {
						t.Errorf("Claude directory was not removed: %v", err)
					}
				}

				return
			}

			if err != nil {
				t.Fatal(err)
			}

			want := readStage(t, stage)

			if !maps.Equal(readStage(t, agents), want) {
				t.Error("unexpected agents installation")
			}

			if !maps.Equal(readStage(t, claude), want) {
				t.Error("unexpected Claude installation")
			}

			saved, err := loadLockFile(root)
			if err != nil {
				t.Fatal(err)
			}

			if !maps.Equal(saved.Skills, lock.Skills) {
				t.Errorf("got %+v, want %+v", saved.Skills, lock.Skills)
			}
		})
	}
}

func TestInstallRollback(t *testing.T) {
	errInstall := errors.New("installation failed")

	tests := []struct {
		name       string
		skills     []string
		modified   []string
		removed    []string
		wantErrors []string
	}{
		{
			name: "empty transaction",
		},
		{
			name:   "single installed copy",
			skills: []string{"review-code"},
		},
		{
			name:   "multiple installed copies",
			skills: []string{"review-code", "write-adr"},
		},
		{
			name:    "already removed copy",
			skills:  []string{"review-code", "write-adr"},
			removed: []string{"review-code"},
		},
		{
			name:       "preserve modified copy",
			skills:     []string{"review-code"},
			modified:   []string{"review-code"},
			wantErrors: []string{"review-code"},
		},
		{
			name:       "continue after rollback failure",
			skills:     []string{"review-code", "write-adr"},
			modified:   []string{"write-adr"},
			wantErrors: []string{"write-adr"},
		},
		{
			name: "report multiple errors in reverse order",
			skills: []string{
				"review-code",
				"write-adr",
				"create-issue",
			},
			modified: []string{
				"review-code",
				"create-issue",
			},
			wantErrors: []string{
				"create-issue",
				"review-code",
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			stage := newTestRoot(t)
			target := newTestRoot(t)

			createTestSkill(t, target, "unrelated-skill")

			const modifiedContent = "Local changes\n"

			var transaction *skillTransaction

			err := withSkillTransaction(func(tx *skillTransaction) error {
				transaction = tx

				for _, name := range tt.skills {
					createTestSkill(t, stage, name)

					checksum, err := skillChecksum(stage, name)
					if err != nil {
						t.Fatal(err)
					}

					if err := tx.copy(stage, target, name, checksum); err != nil {
						t.Fatal(err)
					}
				}

				for _, name := range tt.modified {
					err := target.WriteFile(
						name+"/SKILL.md",
						[]byte(modifiedContent),
						0o600,
					)
					if err != nil {
						t.Fatal(err)
					}
				}

				for _, name := range tt.removed {
					if err := target.RemoveAll(name); err != nil {
						t.Fatal(err)
					}
				}

				return errInstall
			})

			if !errors.Is(err, errInstall) {
				t.Fatalf("original installation error was lost: %v", err)
			}

			if len(transaction.created) != 0 {
				t.Errorf("transaction still contains installed copies")
			}

			for _, name := range tt.skills {
				if slices.Contains(tt.modified, name) {
					data, err := target.ReadFile(name + "/SKILL.md")
					if err != nil {
						t.Fatal(err)
					}

					if string(data) != modifiedContent {
						t.Errorf("local changes to %q were lost", name)
					}

					continue
				}

				_, err := target.Lstat(name)
				if !errors.Is(err, os.ErrNotExist) {
					t.Errorf("skill %q was not removed: %v", name, err)
				}
			}

			data, errRead := target.ReadFile("unrelated-skill/SKILL.md")
			if errRead != nil {
				t.Fatal(errRead)
			}

			if string(data) != "Review code\n" {
				t.Error("unrelated skill was modified")
			}

			message := err.Error()

			count := strings.Count(message, "rolling back skill")
			if count != len(tt.wantErrors) {
				t.Fatalf(
					"got %d rollback errors, want %d",
					count,
					len(tt.wantErrors),
				)
			}

			for _, name := range tt.wantErrors {
				want := fmt.Sprintf("rolling back skill %q", name)

				_, remaining, found := strings.Cut(message, want)
				if !found {
					t.Fatalf("expected rollback error for %q", name)
				}

				message = remaining
			}

			if len(tt.wantErrors) > 0 {
				if !strings.Contains(err.Error(), "has been modified") {
					t.Errorf("expected modified copy error, got %v", err)
				}
			}

			if err := transaction.rollback(); err != nil {
				t.Errorf("repeated rollback failed: %v", err)
			}
		})
	}
}

func TestSkillTransactionBackups(t *testing.T) {
	tests := []struct {
		name       string
		remove     bool
		failBackup bool
		failCopy   bool
		failSave   bool
		wantErr    string
	}{
		{
			name: "successful update",
		},
		{
			name:   "successful removal",
			remove: true,
		},
		{
			name:       "second backup fails",
			failBackup: true,
			wantErr:    "has been modified",
		},
		{
			name:     "second copy fails",
			failCopy: true,
			wantErr:  "inspecting staged skill",
		},
		{
			name:     "saving lock file fails during update",
			failSave: true,
			wantErr:  "replacing lock file",
		},
		{
			name:     "saving lock file fails during removal",
			remove:   true,
			failSave: true,
			wantErr:  "replacing lock file",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			root := newTestRoot(t)
			stage := newTestRoot(t)
			agents := newTestRoot(t)
			claude := newTestRoot(t)

			const name = "review-code"

			createTestSkill(t, agents, name)
			createTestSkill(t, claude, name)
			createTestSkill(t, stage, name)

			oldChecksum, err := skillChecksum(agents, name)
			if err != nil {
				t.Fatal(err)
			}

			err = stage.WriteFile(
				"review-code/SKILL.md",
				[]byte("Updated content\n"),
				0o600,
			)
			if err != nil {
				t.Fatal(err)
			}

			newChecksum, err := skillChecksum(stage, name)
			if err != nil {
				t.Fatal(err)
			}

			if tt.failBackup {
				err := claude.WriteFile(
					"review-code/SKILL.md",
					[]byte("Local changes\n"),
					0o600,
				)
				if err != nil {
					t.Fatal(err)
				}
			}

			if tt.failSave {
				if err := root.MkdirAll(lockFilePath, 0o750); err != nil {
					t.Fatal(err)
				}
			}

			beforeAgents := readStage(t, agents)
			beforeClaude := readStage(t, claude)

			lock := newLockFile()

			lock.Skills[name] = LockedSkill{
				Category: "git",
				TreeSHA:  "aaa",
				Checksum: oldChecksum,
			}

			var transaction *skillTransaction

			err = withSkillTransaction(func(tx *skillTransaction) error {
				transaction = tx

				if err := tx.backup(agents, name, oldChecksum); err != nil {
					return err
				}

				if err := tx.backup(claude, name, oldChecksum); err != nil {
					return err
				}

				if tt.remove {
					delete(lock.Skills, name)
					return saveLockFile(root, lock)
				}

				if err := tx.copy(stage, agents, name, newChecksum); err != nil {
					return err
				}

				source := stage

				if tt.failCopy {
					source = newTestRoot(t)
				}

				if err := tx.copy(source, claude, name, newChecksum); err != nil {
					return err
				}

				lock.Skills[name] = LockedSkill{
					Category: "git",
					TreeSHA:  "bbb",
					Checksum: newChecksum,
				}

				return saveLockFile(root, lock)
			})

			if tt.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
					t.Fatalf("expected error %q, got %v", tt.wantErr, err)
				}
			} else if err != nil {
				t.Fatal(err)
			}

			if len(transaction.created) != 0 {
				t.Error("transaction still contains installed copies")
			}

			if len(transaction.backups) != 0 {
				t.Error("transaction still contains backups")
			}

			for _, target := range []*os.Root{agents, claude} {
				entries, err := fs.ReadDir(target.FS(), ".")
				if err != nil {
					t.Fatal(err)
				}

				for _, entry := range entries {
					if strings.HasPrefix(entry.Name(), ".shoald-backup-") {
						t.Errorf("unexpected backup directory %q", entry.Name())
					}
				}
			}

			if tt.wantErr != "" {
				if !maps.Equal(readStage(t, agents), beforeAgents) {
					t.Error("agents installation was not restored")
				}

				if !maps.Equal(readStage(t, claude), beforeClaude) {
					t.Error("Claude installation was not restored")
				}

				return
			}

			if tt.remove {
				assertPathMissing(t, agents, name)
				assertPathMissing(t, claude, name)
			} else {
				want := readStage(t, stage)

				if !maps.Equal(readStage(t, agents), want) {
					t.Error("unexpected agents installation")
				}

				if !maps.Equal(readStage(t, claude), want) {
					t.Error("unexpected Claude installation")
				}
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

func TestSkillTransactionConflicts(t *testing.T) {
	errUpdate := errors.New("update failed")

	tests := []struct {
		name            string
		modifiedCopies  []string
		modifiedBackups []string
		failUpdate      bool
		wantRestoreErrs []string
		wantCleanupErrs []string
	}{
		{
			name:            "preserve modified installation during rollback",
			modifiedCopies:  []string{"review-code"},
			failUpdate:      true,
			wantRestoreErrs: []string{"review-code"},
		},
		{
			name:            "preserve modified backup during rollback",
			modifiedBackups: []string{"review-code"},
			failUpdate:      true,
			wantRestoreErrs: []string{"review-code"},
		},
		{
			name: "report multiple restore errors in reverse order",
			modifiedBackups: []string{
				"review-code",
				"create-issue",
			},
			failUpdate: true,
			wantRestoreErrs: []string{
				"create-issue",
				"review-code",
			},
		},
		{
			name:            "cleanup failure after successful update",
			modifiedBackups: []string{"review-code"},
			wantCleanupErrs: []string{"review-code"},
		},
		{
			name: "continue cleanup after multiple failures",
			modifiedBackups: []string{
				"review-code",
				"write-adr",
			},
			wantCleanupErrs: []string{
				"review-code",
				"write-adr",
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			root := newTestRoot(t)
			stage := newTestRoot(t)
			target := newTestRoot(t)

			names := []string{
				"review-code",
				"write-adr",
				"create-issue",
			}

			const (
				oldContent      = "Review code\n"
				newContent      = "Updated content\n"
				localContent    = "Local changes\n"
				modifiedContent = "Modified backup\n"
			)

			for _, name := range names {
				createTestSkill(t, target, name)
				createTestSkill(t, stage, name)

				path := filepath.Join(name, "SKILL.md")

				err := stage.WriteFile(path, []byte(newContent), 0o600)
				if err != nil {
					t.Fatal(err)
				}
			}

			oldChecksum, err := skillChecksum(target, names[0])
			if err != nil {
				t.Fatal(err)
			}

			newChecksum, err := skillChecksum(stage, names[0])
			if err != nil {
				t.Fatal(err)
			}

			lock := newLockFile()
			backups := make(map[string]*skillBackup)

			var transaction *skillTransaction

			err = withSkillTransaction(func(tx *skillTransaction) error {
				transaction = tx

				for _, name := range names {
					if err := tx.backup(target, name, oldChecksum); err != nil {
						return err
					}

					backups[name] = tx.backups[len(tx.backups)-1]

					if err := tx.copy(stage, target, name, newChecksum); err != nil {
						return err
					}

					lock.Skills[name] = LockedSkill{
						Category: "git",
						TreeSHA:  "bbb",
						Checksum: newChecksum,
					}
				}

				for _, name := range tt.modifiedCopies {
					path := filepath.Join(name, "SKILL.md")

					err := target.WriteFile(path, []byte(localContent), 0o600)
					if err != nil {
						return err
					}
				}

				for _, name := range tt.modifiedBackups {
					path := filepath.Join(backups[name].path(), "SKILL.md")

					err := target.WriteFile(
						path,
						[]byte(modifiedContent),
						0o600,
					)
					if err != nil {
						return err
					}
				}

				if tt.failUpdate {
					return errUpdate
				}

				return saveLockFile(root, lock)
			})

			if err == nil {
				t.Fatal("expected a transaction error")
			}

			if tt.failUpdate {
				if !errors.Is(err, errUpdate) {
					t.Fatalf("original update error was lost: %v", err)
				}

				assertPathMissing(t, root, lockFilePath)
			} else {
				if !strings.Contains(err.Error(), "changes were applied") {
					t.Fatalf("expected a cleanup error, got %v", err)
				}

				saved, err := loadLockFile(root)
				if err != nil {
					t.Fatal(err)
				}

				if !maps.Equal(saved.Skills, lock.Skills) {
					t.Error("cleanup failure changed the saved lock file")
				}
			}

			if len(transaction.created) != 0 {
				t.Error("transaction still contains installed copies")
			}

			if len(transaction.backups) != 0 {
				t.Error("transaction still contains backups")
			}

			message := err.Error()

			restoreCount := strings.Count(message, "restoring backup for skill")
			if restoreCount != len(tt.wantRestoreErrs) {
				t.Fatalf(
					"got %d restore errors, want %d",
					restoreCount,
					len(tt.wantRestoreErrs),
				)
			}

			cleanupCount := strings.Count(message, "discarding backup for skill")
			if cleanupCount != len(tt.wantCleanupErrs) {
				t.Fatalf(
					"got %d cleanup errors, want %d",
					cleanupCount,
					len(tt.wantCleanupErrs),
				)
			}

			remaining := message

			for _, name := range tt.wantRestoreErrs {
				want := fmt.Sprintf("restoring backup for skill %q", name)

				_, rest, found := strings.Cut(remaining, want)
				if !found {
					t.Fatalf("expected restore error for %q", name)
				}

				remaining = rest
			}

			for _, name := range tt.wantCleanupErrs {
				want := fmt.Sprintf("discarding backup for skill %q", name)

				if !strings.Contains(message, want) {
					t.Errorf("expected cleanup error for %q", name)
				}
			}

			for _, name := range names {
				backup := backups[name]

				modifiedCopy := slices.Contains(tt.modifiedCopies, name)
				modifiedBackup := slices.Contains(tt.modifiedBackups, name)

				if modifiedCopy || modifiedBackup {
					path := filepath.Join(backup.path(), "SKILL.md")

					data, err := target.ReadFile(path)
					if err != nil {
						t.Fatal(err)
					}

					want := oldContent
					if modifiedBackup {
						want = modifiedContent
					}

					if string(data) != want {
						t.Errorf("unexpected backup content for %q", name)
					}
				} else {
					assertPathMissing(t, target, backup.dir)
				}

				if tt.failUpdate && modifiedBackup && !modifiedCopy {
					assertPathMissing(t, target, name)
					continue
				}

				path := filepath.Join(name, "SKILL.md")

				data, err := target.ReadFile(path)
				if err != nil {
					t.Fatal(err)
				}

				want := newContent

				switch {
				case modifiedCopy:
					want = localContent
				case tt.failUpdate:
					want = oldContent
				}

				if string(data) != want {
					t.Errorf(
						"skill %q: got %q, want %q",
						name,
						data,
						want,
					)
				}
			}
		})
	}
}
