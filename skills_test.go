package main

import (
	"bytes"
	"errors"
	"io"
	"testing"

	"github.com/shoald/gh-shoald/internal/skills"
)

func TestPrintSkills(t *testing.T) {
	tests := []struct {
		name    string
		entries []skills.ListEntry
		want    string
	}{
		{
			name: "empty list",
			want: "No skills found.\n",
		},
		{
			name: "multiple installation states",
			entries: []skills.ListEntry{
				{
					Skill: skills.Skill{
						Name:     "write-adr",
						Category: "docs",
					},
					State: skills.SkillState{
						Agents: skills.NotInstalled,
						Claude: skills.Unmanaged,
					},
					InCatalog: true,
				},
				{
					Skill: skills.Skill{
						Name:     "review-code",
						Category: "git",
					},
					State: skills.SkillState{
						Agents:          skills.Modified,
						Claude:          skills.Missing,
						UpdateAvailable: true,
					},
					InCatalog: true,
				},
				{
					Skill: skills.Skill{
						Name:     "old-skill",
						Category: "git",
					},
					State: skills.SkillState{
						Agents: skills.Installed,
						Claude: skills.Installed,
					},
					InCatalog: false,
				},
			},
			want: `CATEGORY  SKILL        .AGENTS        .CLAUDE    UPDATE
docs      write-adr    not installed  unmanaged  -
git       review-code  modified       missing    available
git       old-skill    installed      installed  removed upstream
`,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var buf bytes.Buffer

			if err := printSkills(&buf, tt.entries); err != nil {
				t.Fatal(err)
			}

			got := buf.String()
			if got != tt.want {
				t.Errorf("got:\n%s\nwant:\n%s", got, tt.want)
			}
		})
	}
}

type failingWriter struct{}

func (failingWriter) Write([]byte) (int, error) {
	return 0, io.ErrClosedPipe
}

func TestPrintSkillsWriterError(t *testing.T) {
	tests := []struct {
		name    string
		entries []skills.ListEntry
	}{
		{
			name: "empty list",
		},
		{
			name: "non-empty list",
			entries: []skills.ListEntry{
				{
					Skill: skills.Skill{
						Name:     "review-code",
						Category: "git",
					},
					InCatalog: true,
				},
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := printSkills(failingWriter{}, tt.entries)

			if !errors.Is(err, io.ErrClosedPipe) {
				t.Errorf("expected closed pipe error, got %v", err)
			}
		})
	}
}
