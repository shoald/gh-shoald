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

func TestParseRemoveArgs(t *testing.T) {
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
			wantErr: "skills remove accepts at most one skill name",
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
			name:    "all explicitly disabled",
			args:    []string{"--all=false"},
			wantErr: "specify exactly one",
		},
		{
			name:    "unsupported force flag",
			args:    []string{"--force", "review-code"},
			wantErr: "flag provided but not defined",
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
			got, err := parseRemoveArgs(tt.args)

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

func TestPrintRemoveResults(t *testing.T) {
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
		results    []skills.RemoveResult
		wantStdout string
		wantStderr string
		wantErr    string
	}{
		{
			name:       "empty results",
			wantStdout: "No installed skills found.\n",
		},
		{
			name: "removed skill",
			results: []skills.RemoveResult{
				{
					Skill:  reviewCode,
					Action: skills.RemoveSkill,
				},
			},
			wantStdout: "Removed review-code\n",
		},
		{
			name: "removed stale lock entry",
			results: []skills.RemoveResult{
				{
					Skill:  reviewCode,
					Action: skills.RemoveLockEntry,
				},
			},
			wantStdout: "Removed stale lock entry for review-code\n",
		},
		{
			name: "modified installation",
			results: []skills.RemoveResult{
				{
					Skill:  reviewCode,
					Action: skills.RemoveSkipModified,
				},
			},
			wantStderr: "Warning: skipped review-code (locally modified)\n",
		},
		{
			name: "mixed removal results",
			results: []skills.RemoveResult{
				{
					Skill:  reviewCode,
					Action: skills.RemoveSkill,
				},
				{
					Skill:  writeADR,
					Action: skills.RemoveSkipModified,
				},
				{
					Skill:  createPR,
					Action: skills.RemoveLockEntry,
				},
			},
			wantStdout: "Removed review-code\n" +
				"Removed stale lock entry for create-pull-request\n",
			wantStderr: "Warning: skipped write-adr (locally modified)\n",
		},
		{
			name: "multiple warnings",
			results: []skills.RemoveResult{
				{
					Skill:  reviewCode,
					Action: skills.RemoveSkipModified,
				},
				{
					Skill:  writeADR,
					Action: skills.RemoveSkipModified,
				},
			},
			wantStderr: "Warning: skipped review-code (locally modified)\n" +
				"Warning: skipped write-adr (locally modified)\n",
		},
		{
			name: "unknown remove action",
			results: []skills.RemoveResult{
				{
					Skill:  reviewCode,
					Action: skills.RemoveAction("unknown"),
				},
			},
			wantErr: `unknown remove action "unknown"`,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var stdout bytes.Buffer
			var stderr bytes.Buffer

			err := printRemoveResults(&stdout, &stderr, tt.results)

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

func TestPrintRemoveResultsWriterError(t *testing.T) {
	skill := skills.Skill{
		Name:     "review-code",
		Category: "git",
	}

	tests := []struct {
		name    string
		stdout  io.Writer
		stderr  io.Writer
		results []skills.RemoveResult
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
			results: []skills.RemoveResult{
				{
					Skill:  skill,
					Action: skills.RemoveSkill,
				},
			},
		},
		{
			name:   "stderr failure",
			stdout: io.Discard,
			stderr: failingWriter{},
			results: []skills.RemoveResult{
				{
					Skill:  skill,
					Action: skills.RemoveSkipModified,
				},
			},
		},
		{
			name:   "stderr failure after successful stdout write",
			stdout: io.Discard,
			stderr: failingWriter{},
			results: []skills.RemoveResult{
				{
					Skill:  skill,
					Action: skills.RemoveSkill,
				},
				{
					Skill:  skill,
					Action: skills.RemoveSkipModified,
				},
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := printRemoveResults(tt.stdout, tt.stderr, tt.results)

			if !errors.Is(err, io.ErrClosedPipe) {
				t.Errorf("expected closed pipe error, got %v", err)
			}
		})
	}
}
