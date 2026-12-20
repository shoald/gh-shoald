package skills

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func createTestSkill(t *testing.T, root *os.Root, dir string) {
	t.Helper()

	refs := filepath.Join(dir, "references")
	if err := root.MkdirAll(refs, 0o750); err != nil {
		t.Fatal(err)
	}

	files := map[string]string{
		"SKILL.md":              "Review code\n",
		"references/example.md": "Example\n",
	}

	for name, content := range files {
		path := filepath.Join(dir, name)
		if err := root.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

func TestSkillChecksum(t *testing.T) {
	root := newTestRoot(t)

	dirs := []string{
		".agents/skills/review-code",
		".claude/skills/review-code",
	}

	const want = "ad5203e2489439d1e401db1180634cbe" +
		"1e38be58c54df97881b068f4ee346006"

	for _, dir := range dirs {
		t.Run(dir, func(t *testing.T) {
			createTestSkill(t, root, dir)

			got, err := skillChecksum(root, dir)
			if err != nil {
				t.Fatal(err)
			}

			if got != want {
				t.Errorf("got %s, want %s", got, want)
			}
		})
	}
}

func TestSkillChecksumChanges(t *testing.T) {
	tests := []struct {
		name   string
		change func(*os.Root) error
	}{
		{
			name: "modify skill content",
			change: func(root *os.Root) error {
				return root.WriteFile(
					"skill/SKILL.md",
					[]byte("Updated content\n"),
					0o600,
				)
			},
		},
		{
			name: "modify nested file",
			change: func(root *os.Root) error {
				return root.WriteFile(
					"skill/references/example.md",
					[]byte("Updated example\n"),
					0o600,
				)
			},
		},
		{
			name: "add file",
			change: func(root *os.Root) error {
				return root.WriteFile(
					"skill/extra.md",
					[]byte("Extra content\n"),
					0o600,
				)
			},
		},
		{
			name: "remove file",
			change: func(root *os.Root) error {
				return root.Remove("skill/references/example.md")
			},
		},
		{
			name: "rename file",
			change: func(root *os.Root) error {
				return root.Rename(
					"skill/references/example.md",
					"skill/references/renamed.md",
				)
			},
		},
		{
			name: "move file",
			change: func(root *os.Root) error {
				return root.Rename(
					"skill/references/example.md",
					"skill/example.md",
				)
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			root := newTestRoot(t)
			createTestSkill(t, root, "skill")

			before, err := skillChecksum(root, "skill")
			if err != nil {
				t.Fatal(err)
			}

			if err := tt.change(root); err != nil {
				t.Fatal(err)
			}

			after, err := skillChecksum(root, "skill")
			if err != nil {
				t.Fatal(err)
			}

			if before == after {
				t.Error("expected checksum to change")
			}
		})
	}
}

func TestSkillChecksumMissingDirectory(t *testing.T) {
	root := newTestRoot(t)

	_, err := skillChecksum(root, "missing")
	if !errors.Is(err, os.ErrNotExist) {
		t.Errorf("expected os.ErrNotExist, got %v", err)
	}
}

func TestSkillChecksumSymlink(t *testing.T) {
	t.Run("symlink inside skill", func(t *testing.T) {
		root := newTestRoot(t)
		createTestSkill(t, root, "skill")

		if err := root.Symlink("SKILL.md", "skill/link"); err != nil {
			t.Fatal(err)
		}

		_, err := skillChecksum(root, "skill")
		if err == nil || !strings.Contains(err.Error(), "unsupported file type") {
			t.Fatalf("expected unsupported file type error, got %v", err)
		}
	})

	t.Run("symlink as skill directory", func(t *testing.T) {
		root := newTestRoot(t)
		createTestSkill(t, root, "skill")

		if err := root.Symlink("skill", "linked-skill"); err != nil {
			t.Fatal(err)
		}

		_, err := skillChecksum(root, "linked-skill")
		if err == nil || !strings.Contains(err.Error(), "expected a directory") {
			t.Fatalf("expected directory error, got %v", err)
		}
	})
}
