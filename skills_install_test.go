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

func TestParseInstallArgs(t *testing.T) {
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
			name: "all skills",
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
			wantErr: "accepts at most one skill name",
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
			name:    "all selection methods",
			args:    []string{"--all", "--category", "git", "review-code"},
			wantErr: "specify exactly one",
		},
		{
			name:    "missing category value",
			args:    []string{"--category"},
			wantErr: "flag needs an argument",
		},
		{
			name:    "empty category",
			args:    []string{"--category", ""},
			wantErr: "specify a valid category",
		},
		{
			name:    "empty category with equals sign",
			args:    []string{"--category="},
			wantErr: "specify a valid category",
		},
		{
			name:    "whitespace category",
			args:    []string{"--category", "   "},
			wantErr: "specify a valid category",
		},
		{
			name:    "flag as category value",
			args:    []string{"--category", "--all"},
			wantErr: "specify a valid category",
		},
		{
			name:    "duplicate category flag",
			args:    []string{"--category", "git", "--category", "docs"},
			wantErr: "specify --category only once",
		},
		{
			name:    "unknown flag",
			args:    []string{"--unknown"},
			wantErr: "flag provided but not defined",
		},
		{
			name:    "invalid boolean value",
			args:    []string{"--all=invalid"},
			wantErr: "invalid boolean value",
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
			got, err := parseInstallArgs(tt.args)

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

func TestPrintInstallResults(t *testing.T) {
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
		results    []skills.InstallResult
		wantStdout string
		wantStderr string
		wantErr    string
	}{
		{
			name:       "empty results",
			wantStdout: "No skills found.\n",
		},
		{
			name: "new installation",
			results: []skills.InstallResult{
				{
					Skill:  reviewCode,
					Action: skills.InstallNew,
				},
			},
			wantStdout: "Installed review-code\n",
		},
		{
			name: "repaired installation",
			results: []skills.InstallResult{
				{
					Skill:  reviewCode,
					Action: skills.RepairMissing,
				},
			},
			wantStdout: "Repaired review-code\n",
		},
		{
			name: "already installed",
			results: []skills.InstallResult{
				{
					Skill:  reviewCode,
					Action: skills.SkipInstalled,
				},
			},
			wantStdout: "Skipped review-code (already installed)\n",
		},
		{
			name: "modified installation",
			results: []skills.InstallResult{
				{
					Skill:  reviewCode,
					Action: skills.SkipModified,
				},
			},
			wantStderr: "Warning: skipped review-code (locally modified)\n",
		},
		{
			name: "unmanaged installation",
			results: []skills.InstallResult{
				{
					Skill:  reviewCode,
					Action: skills.SkipUnmanaged,
				},
			},
			wantStderr: "Warning: skipped review-code (unmanaged)\n",
		},
		{
			name: "update required",
			results: []skills.InstallResult{
				{
					Skill:  reviewCode,
					Action: skills.SkipNeedsUpdate,
				},
			},
			wantStderr: "Warning: skipped review-code (an update is required)\n",
		},
		{
			name: "mixed installation results",
			results: []skills.InstallResult{
				{
					Skill:  reviewCode,
					Action: skills.InstallNew,
				},
				{
					Skill:  writeADR,
					Action: skills.SkipModified,
				},
				{
					Skill:  createPR,
					Action: skills.RepairMissing,
				},
			},
			wantStdout: "Installed review-code\n" +
				"Repaired create-pull-request\n",
			wantStderr: "Warning: skipped write-adr (locally modified)\n",
		},
		{
			name: "multiple warnings",
			results: []skills.InstallResult{
				{
					Skill:  reviewCode,
					Action: skills.SkipUnmanaged,
				},
				{
					Skill:  writeADR,
					Action: skills.SkipNeedsUpdate,
				},
			},
			wantStderr: "Warning: skipped review-code (unmanaged)\n" +
				"Warning: skipped write-adr (an update is required)\n",
		},
		{
			name: "unknown install action",
			results: []skills.InstallResult{
				{
					Skill:  reviewCode,
					Action: skills.InstallAction("unknown"),
				},
			},
			wantErr: `unknown install action "unknown"`,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var stdout bytes.Buffer
			var stderr bytes.Buffer

			err := printInstallResults(&stdout, &stderr, tt.results)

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

func TestPrintInstallResultsWriterError(t *testing.T) {
	skill := skills.Skill{
		Name:     "review-code",
		Category: "git",
	}

	tests := []struct {
		name    string
		stdout  io.Writer
		stderr  io.Writer
		results []skills.InstallResult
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
			results: []skills.InstallResult{
				{
					Skill:  skill,
					Action: skills.InstallNew,
				},
			},
		},
		{
			name:   "stderr failure",
			stdout: io.Discard,
			stderr: failingWriter{},
			results: []skills.InstallResult{
				{
					Skill:  skill,
					Action: skills.SkipModified,
				},
			},
		},
		{
			name:   "stderr failure after successful stdout write",
			stdout: io.Discard,
			stderr: failingWriter{},
			results: []skills.InstallResult{
				{
					Skill:  skill,
					Action: skills.InstallNew,
				},
				{
					Skill:  skill,
					Action: skills.SkipUnmanaged,
				},
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := printInstallResults(tt.stdout, tt.stderr, tt.results)

			if !errors.Is(err, io.ErrClosedPipe) {
				t.Errorf("expected closed pipe error, got %v", err)
			}
		})
	}
}
