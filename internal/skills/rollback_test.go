package skills

import (
	"errors"
	"fmt"
	"maps"
	"os"
	"slices"
	"strings"
	"testing"
)

func TestWithInstallTransaction(t *testing.T) {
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

			err = withInstallTransaction(func(tx *installTransaction) error {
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

			var transaction *installTransaction

			err := withInstallTransaction(func(tx *installTransaction) error {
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
