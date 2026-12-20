package main

import (
	"bytes"
	"errors"
	"flag"
	"io"
	"strings"
	"testing"

	"github.com/shoald/gh-shoald/internal/skills"
)

func TestParseUpdateArgs(t *testing.T) {
	tests := []struct {
		name     string
		args     []string
		want     skills.Selection
		wantErr  string
		wantHelp bool
	}{
		{
			name: "skill name",
			args: []string{"review-code"},
			want: skills.Selection{Name: "review-code"},
		},
		{
			name: "category",
			args: []string{"--category", "git"},
			want: skills.Selection{Category: "git"},
		},
		{
			name: "category with equals sign",
			args: []string{"--category=git"},
			want: skills.Selection{Category: "git"},
		},
		{
			name: "all installed skills",
			args: []string{"--all"},
			want: skills.Selection{All: true},
		},
		{
			name:    "empty arguments",
			wantErr: "specify exactly one",
		},
		{
			name:    "multiple skill names",
			args:    []string{"review-code", "write-adr"},
			wantErr: "skills update accepts at most one skill name",
		},
		{
			name:    "skill name and category",
			args:    []string{"--category", "git", "review-code"},
			wantErr: "specify exactly one",
		},
		{
			name:    "skill name and all",
			args:    []string{"--all", "review-code"},
			wantErr: "specify exactly one",
		},
		{
			name:    "category and all",
			args:    []string{"--category", "git", "--all"},
			wantErr: "specify exactly one",
		},
		{
			name:    "unknown flag",
			args:    []string{"--unknown"},
			wantErr: "flag provided but not defined",
		},
		{
			name:     "long help flag",
			args:     []string{"--help"},
			wantHelp: true,
		},
		{
			name:     "short help flag",
			args:     []string{"-h"},
			wantHelp: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := parseUpdateArgs(tt.args)

			switch {
			case tt.wantHelp:
				if !errors.Is(err, flag.ErrHelp) {
					t.Fatalf("expected flag.ErrHelp, got %v", err)
				}

			case tt.wantErr != "":
				if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
					t.Fatalf("expected error %q, got %v", tt.wantErr, err)
				}

			default:
				if err != nil {
					t.Fatal(err)
				}
			}

			if got != tt.want {
				t.Errorf("got %+v, want %+v", got, tt.want)
			}
		})
	}
}

func TestPrintUpdateResults(t *testing.T) {
	reviewCode := skills.Skill{
		Name:     "review-code",
		Category: "git",
	}

	writeADR := skills.Skill{
		Name:     "write-adr",
		Category: "docs",
	}

	createPR := skills.Skill{
		Name:     "create-pull-request",
		Category: "git",
	}

	tests := []struct {
		name       string
		results    []skills.UpdateResult
		wantStdout string
		wantStderr string
		wantErr    string
	}{
		{
			name:       "empty results",
			wantStdout: "No installed skills found.\n",
		},
		{
			name: "updated skill",
			results: []skills.UpdateResult{
				{
					Skill:  reviewCode,
					Action: skills.UpdateSkill,
				},
			},
			wantStdout: "Updated review-code\n",
		},
		{
			name: "already up to date",
			results: []skills.UpdateResult{
				{
					Skill:  reviewCode,
					Action: skills.UpdateSkipCurrent,
				},
			},
			wantStdout: "Skipped review-code (already up to date)\n",
		},
		{
			name: "modified installation",
			results: []skills.UpdateResult{
				{
					Skill:  reviewCode,
					Action: skills.UpdateSkipModified,
				},
			},
			wantStderr: "Warning: skipped review-code (locally modified)\n",
		},
		{
			name: "missing installation",
			results: []skills.UpdateResult{
				{
					Skill:  reviewCode,
					Action: skills.UpdateSkipMissing,
				},
			},
			wantStderr: "Warning: skipped review-code (missing installation)\n",
		},
		{
			name: "skill removed upstream",
			results: []skills.UpdateResult{
				{
					Skill:  reviewCode,
					Action: skills.UpdateSkipRemoved,
				},
			},
			wantStderr: "Warning: skipped review-code (removed upstream)\n",
		},
		{
			name: "mixed update results",
			results: []skills.UpdateResult{
				{
					Skill:  reviewCode,
					Action: skills.UpdateSkill,
				},
				{
					Skill:  writeADR,
					Action: skills.UpdateSkipModified,
				},
				{
					Skill:  createPR,
					Action: skills.UpdateSkipCurrent,
				},
			},
			wantStdout: "Updated review-code\n" +
				"Skipped create-pull-request (already up to date)\n",
			wantStderr: "Warning: skipped write-adr (locally modified)\n",
		},
		{
			name: "multiple warnings",
			results: []skills.UpdateResult{
				{
					Skill:  reviewCode,
					Action: skills.UpdateSkipModified,
				},
				{
					Skill:  writeADR,
					Action: skills.UpdateSkipMissing,
				},
				{
					Skill:  createPR,
					Action: skills.UpdateSkipRemoved,
				},
			},
			wantStderr: "Warning: skipped review-code (locally modified)\n" +
				"Warning: skipped write-adr (missing installation)\n" +
				"Warning: skipped create-pull-request (removed upstream)\n",
		},
		{
			name: "unknown update action",
			results: []skills.UpdateResult{
				{
					Skill:  reviewCode,
					Action: skills.UpdateAction("unknown"),
				},
			},
			wantErr: `unknown update action "unknown"`,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var stdout bytes.Buffer
			var stderr bytes.Buffer

			err := printUpdateResults(&stdout, &stderr, tt.results)

			if tt.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
					t.Fatalf("expected error %q, got %v", tt.wantErr, err)
				}
			} else if err != nil {
				t.Fatal(err)
			}

			if got := stdout.String(); got != tt.wantStdout {
				t.Errorf("stdout: got %q, want %q", got, tt.wantStdout)
			}

			if got := stderr.String(); got != tt.wantStderr {
				t.Errorf("stderr: got %q, want %q", got, tt.wantStderr)
			}
		})
	}
}

func TestPrintUpdateResultsWriterError(t *testing.T) {
	skill := skills.Skill{
		Name:     "review-code",
		Category: "git",
	}

	tests := []struct {
		name    string
		stdout  io.Writer
		stderr  io.Writer
		results []skills.UpdateResult
	}{
		{
			name:   "empty results",
			stdout: failingWriter{},
			stderr: io.Discard,
		},
		{
			name:   "stdout failure",
			stdout: failingWriter{},
			stderr: io.Discard,
			results: []skills.UpdateResult{
				{
					Skill:  skill,
					Action: skills.UpdateSkill,
				},
			},
		},
		{
			name:   "stderr failure",
			stdout: io.Discard,
			stderr: failingWriter{},
			results: []skills.UpdateResult{
				{
					Skill:  skill,
					Action: skills.UpdateSkipModified,
				},
			},
		},
		{
			name:   "stderr failure after successful stdout write",
			stdout: io.Discard,
			stderr: failingWriter{},
			results: []skills.UpdateResult{
				{
					Skill:  skill,
					Action: skills.UpdateSkill,
				},
				{
					Skill:  skill,
					Action: skills.UpdateSkipMissing,
				},
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := printUpdateResults(tt.stdout, tt.stderr, tt.results)

			if !errors.Is(err, io.ErrClosedPipe) {
				t.Errorf("expected closed pipe error, got %v", err)
			}
		})
	}
}
