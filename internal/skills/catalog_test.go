package skills

import (
	"slices"
	"strings"
	"testing"
)

func tree(path, sha string) treeEntry {
	return treeEntry{
		Path: path,
		Type: "tree",
		Mode: "040000",
		SHA:  sha,
	}
}

func blob(path string) treeEntry {
	return treeEntry{
		Path: path,
		Type: "blob",
		Mode: "100644",
		SHA:  "blob-sha",
	}
}

func TestDiscoverSkills(t *testing.T) {
	tests := []struct {
		name    string
		entries []treeEntry
		want    []Skill
		wantErr string
	}{
		{
			name: "empty tree",
		},
		{
			name: "single skill",
			entries: []treeEntry{
				tree("skills/git/review-code", "aaa"),
				blob("skills/git/review-code/SKILL.md"),
			},
			want: []Skill{
				{Name: "review-code", Category: "git", TreeSHA: "aaa"},
			},
		},
		{
			name: "multiple skills",
			entries: []treeEntry{
				tree("skills/git/review-code", "aaa"),
				blob("skills/git/review-code/SKILL.md"),
				tree("skills/docs/write-adr", "bbb"),
				blob("skills/docs/write-adr/SKILL.md"),
			},
			want: []Skill{
				{Name: "review-code", Category: "git", TreeSHA: "aaa"},
				{Name: "write-adr", Category: "docs", TreeSHA: "bbb"},
			},
		},
		{
			name: "ignore invalid paths",
			entries: []treeEntry{
				blob("SKILL.md"),
				blob("skills/example/SKILL.md"),
				blob("docs/git/review-code/SKILL.md"),
				blob("skills/git/review-code/references/SKILL.md"),
			},
		},
		{
			name: "ignore directories without SKILL.md",
			entries: []treeEntry{
				tree("skills/git/review-code", "aaa"),
				blob("skills/git/review-code/README.md"),
			},
		},
		{
			name: "ignore symlinks",
			entries: []treeEntry{
				tree("skills/git/review-code", "aaa"),
				{
					Path: "skills/git/review-code/SKILL.md",
					Type: "blob",
					Mode: "120000",
				},
			},
		},
		{
			name: "accept executable SKILL.md",
			entries: []treeEntry{
				tree("skills/git/review-code", "aaa"),
				{
					Path: "skills/git/review-code/SKILL.md",
					Type: "blob",
					Mode: "100755",
				},
			},
			want: []Skill{
				{Name: "review-code", Category: "git", TreeSHA: "aaa"},
			},
		},
		{
			name: "duplicate skill name",
			entries: []treeEntry{
				tree("skills/git/review-code", "aaa"),
				blob("skills/git/review-code/SKILL.md"),
				tree("skills/dev/review-code", "bbb"),
				blob("skills/dev/review-code/SKILL.md"),
			},
			wantErr: `duplicate skill "review-code"`,
		},
		{
			name: "missing parent tree",
			entries: []treeEntry{
				blob("skills/git/review-code/SKILL.md"),
			},
			wantErr: `missing tree for "skills/git/review-code"`,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := discoverSkills(tt.entries)

			if tt.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
					t.Fatalf("got error %v, want %q", err, tt.wantErr)
				}
				return
			}

			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}

			if !slices.Equal(got, tt.want) {
				t.Errorf("got %+v, want %+v", got, tt.want)
			}
		})
	}
}
