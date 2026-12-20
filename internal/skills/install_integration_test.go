package skills

import (
	"bytes"
	"errors"
	"io"
	"io/fs"
	"maps"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/cli/go-gh/v2/pkg/api"
)

func newInstallClient(
	t *testing.T,
	archive []byte,
	status int,
	wantRequests int,
	onRequest func(),
) *api.RESTClient {
	t.Helper()

	requests := 0

	transport := roundTripFunc(func(r *http.Request) (*http.Response, error) {
		requests++

		if r.Method != http.MethodGet {
			t.Errorf("unexpected method %q", r.Method)
		}

		wantPath := "/repos/shoald/agent-skills/tarball/abc"

		if r.URL.Path != wantPath {
			t.Errorf("got path %q, want %q", r.URL.Path, wantPath)
		}

		if onRequest != nil {
			onRequest()
		}

		return &http.Response{
			StatusCode: status,
			Status:     http.StatusText(status),
			Header:     make(http.Header),
			Body:       io.NopCloser(bytes.NewReader(archive)),
			Request:    r,
		}, nil
	})

	client, err := api.NewRESTClient(api.ClientOptions{
		Host:         "github.com",
		APIHost:      "api.github.com",
		AuthToken:    "test-token",
		Transport:    transport,
		LogIgnoreEnv: true,
	})
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		if requests != wantRequests {
			t.Errorf("got %d requests, want %d", requests, wantRequests)
		}
	})

	return client
}

func assertNoStagingDir(t *testing.T, root *os.Root) {
	t.Helper()

	entries, err := fs.ReadDir(root.FS(), ".")
	if err != nil {
		t.Fatal(err)
	}

	for _, entry := range entries {
		if strings.HasPrefix(entry.Name(), ".shoald-skills-") {
			t.Errorf("staging directory was not removed: %s", entry.Name())
		}
	}
}

func TestInstall(t *testing.T) {
	reviewCode := Skill{
		Name:     "review-code",
		Category: "git",
		TreeSHA:  "aaa",
	}

	createPR := Skill{
		Name:     "create-pull-request",
		Category: "git",
		TreeSHA:  "bbb",
	}

	writeADR := Skill{
		Name:     "write-adr",
		Category: "docs",
		TreeSHA:  "ccc",
	}

	catalog := &Catalog{
		CommitSHA: "abc",
		Skills:    []Skill{reviewCode, createPR, writeADR},
	}

	installArchiveEntries := []archiveEntry{
		{
			name:    "repo-abc/skills/git/review-code/SKILL.md",
			content: "Review code\n",
		},
		{
			name:    "repo-abc/skills/git/review-code/references/example.md",
			content: "Example\n",
		},
		{
			name:    "repo-abc/skills/git/create-pull-request/SKILL.md",
			content: "Create a pull request\n",
		},
		{
			name:    "repo-abc/skills/docs/write-adr/SKILL.md",
			content: "Write an ADR\n",
		},
	}

	archive := createTestArchive(t, installArchiveEntries)

	notInstalled := SkillState{
		Agents: NotInstalled,
		Claude: NotInstalled,
	}

	newReview := InstallResult{
		Skill:  reviewCode,
		Before: notInstalled,
		Action: InstallNew,
	}

	newPR := InstallResult{
		Skill:  createPR,
		Before: notInstalled,
		Action: InstallNew,
	}

	newADR := InstallResult{
		Skill:  writeADR,
		Before: notInstalled,
		Action: InstallNew,
	}

	tests := []struct {
		name         string
		selection    Selection
		setup        func(*testing.T, *os.Root)
		want         []InstallResult
		wantRequests int
	}{
		{
			name:         "install by name",
			selection:    Selection{Name: "review-code"},
			want:         []InstallResult{newReview},
			wantRequests: 1,
		},
		{
			name:         "install by category",
			selection:    Selection{Category: "git"},
			want:         []InstallResult{newReview, newPR},
			wantRequests: 1,
		},
		{
			name:         "install all skills",
			selection:    Selection{All: true},
			want:         []InstallResult{newReview, newPR, newADR},
			wantRequests: 1,
		},
		{
			name:      "already installed",
			selection: Selection{Name: "review-code"},
			setup: func(t *testing.T, root *os.Root) {
				t.Helper()

				setupLockedSkill(t, root, reviewCode)
			},
			want: []InstallResult{
				{
					Skill: reviewCode,
					Before: SkillState{
						Agents: Installed,
						Claude: Installed,
					},
					Action: SkipInstalled,
				},
			},
		},
		{
			name:      "modified installation",
			selection: Selection{Name: "review-code"},
			setup: func(t *testing.T, root *os.Root) {
				t.Helper()

				setupLockedSkill(t, root, reviewCode)

				err := root.WriteFile(
					".agents/skills/review-code/SKILL.md",
					[]byte("Local changes\n"),
					0o600,
				)
				if err != nil {
					t.Fatal(err)
				}
			},
			want: []InstallResult{
				{
					Skill: reviewCode,
					Before: SkillState{
						Agents: Modified,
						Claude: Installed,
					},
					Action: SkipModified,
				},
			},
		},
		{
			name:      "unmanaged installation",
			selection: Selection{Name: "review-code"},
			setup: func(t *testing.T, root *os.Root) {
				t.Helper()

				createTestSkill(t, root, ".claude/skills/review-code")
			},
			want: []InstallResult{
				{
					Skill: reviewCode,
					Before: SkillState{
						Agents: NotInstalled,
						Claude: Unmanaged,
					},
					Action: SkipUnmanaged,
				},
			},
		},
		{
			name:      "repair missing installation",
			selection: Selection{Name: "review-code"},
			setup: func(t *testing.T, root *os.Root) {
				t.Helper()

				setupLockedSkill(t, root, reviewCode)

				dir := filepath.Join(claudeDir, reviewCode.Name)
				if err := root.RemoveAll(dir); err != nil {
					t.Fatal(err)
				}
			},
			want: []InstallResult{
				{
					Skill: reviewCode,
					Before: SkillState{
						Agents: Installed,
						Claude: Missing,
					},
					Action: RepairMissing,
				},
			},
			wantRequests: 1,
		},
		{
			name:      "skip repair when an update is available",
			selection: Selection{Name: "review-code"},
			setup: func(t *testing.T, root *os.Root) {
				t.Helper()

				old := reviewCode
				old.TreeSHA = "old"

				setupLockedSkill(t, root, old)

				dir := filepath.Join(agentsDir, reviewCode.Name)
				if err := root.RemoveAll(dir); err != nil {
					t.Fatal(err)
				}
			},
			want: []InstallResult{
				{
					Skill: reviewCode,
					Before: SkillState{
						Agents:          Missing,
						Claude:          Installed,
						UpdateAvailable: true,
					},
					Action: SkipNeedsUpdate,
				},
			},
		},
		{
			name:      "install all and preserve unmanaged skills",
			selection: Selection{All: true},
			setup: func(t *testing.T, root *os.Root) {
				t.Helper()

				createTestSkill(t, root, ".agents/skills/review-code")
			},
			want: []InstallResult{
				{
					Skill: reviewCode,
					Before: SkillState{
						Agents: Unmanaged,
						Claude: NotInstalled,
					},
					Action: SkipUnmanaged,
				},
				newPR,
				newADR,
			},
			wantRequests: 1,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			root := newTestRoot(t)

			if tt.setup != nil {
				tt.setup(t, root)
			}

			before := readStage(t, root)

			lock, err := loadLockFile(root)
			if err != nil {
				t.Fatal(err)
			}

			client := newInstallClient(
				t,
				archive,
				http.StatusOK,
				tt.wantRequests,
				nil,
			)

			got, err := Install(
				t.Context(),
				root,
				client,
				catalog,
				tt.selection,
			)
			if err != nil {
				t.Fatal(err)
			}

			if !slices.Equal(got, tt.want) {
				t.Fatalf("got %+v, want %+v", got, tt.want)
			}

			assertNoStagingDir(t, root)

			if tt.wantRequests == 0 {
				after := readStage(t, root)

				if !maps.Equal(before, after) {
					t.Error("files changed during a skipped installation")
				}

				return
			}

			wantFiles := maps.Clone(before)

			for _, result := range tt.want {
				switch result.Action {
				case InstallNew, RepairMissing:
				default:
					continue
				}

				skill := result.Skill
				prefix := "repo-abc/" + skill.Path() + "/"

				for _, entry := range installArchiveEntries {
					path, ok := strings.CutPrefix(entry.name, prefix)
					if !ok {
						continue
					}

					for _, dir := range []string{agentsDir, claudeDir} {
						dest := dir + "/" + skill.Name + "/" + path
						wantFiles[dest] = entry.content
					}
				}

				dir := filepath.Join(agentsDir, skill.Name)

				checksum, err := skillChecksum(root, dir)
				if err != nil {
					t.Fatal(err)
				}

				lock.Skills[skill.Name] = LockedSkill{
					Category: skill.Category,
					TreeSHA:  skill.TreeSHA,
					Checksum: checksum,
				}
			}

			gotFiles := readStage(t, root)

			delete(gotFiles, lockFilePath)
			delete(wantFiles, lockFilePath)

			if !maps.Equal(gotFiles, wantFiles) {
				t.Errorf("got files %v, want %v", gotFiles, wantFiles)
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

func TestInstallErrors(t *testing.T) {
	skill := Skill{
		Name:     "review-code",
		Category: "git",
		TreeSHA:  "aaa",
	}

	catalog := &Catalog{
		CommitSHA: "abc",
		Skills:    []Skill{skill},
	}

	archive := createTestArchive(t, []archiveEntry{
		{
			name:    "repo-abc/skills/git/review-code/SKILL.md",
			content: "Review code\n",
		},
		{
			name:    "repo-abc/skills/git/review-code/references/example.md",
			content: "Example\n",
		},
	})

	modifiedArchive := createTestArchive(t, []archiveEntry{
		{
			name:    "repo-abc/skills/git/review-code/SKILL.md",
			content: "Unexpected content\n",
		},
	})

	tests := []struct {
		name         string
		selection    Selection
		archive      []byte
		status       int
		setup        func(*testing.T, *os.Root)
		failSave     bool
		wantRequests int
		wantErr      string
	}{
		{
			name:    "invalid selection",
			wantErr: "specify exactly one",
		},
		{
			name:      "unknown skill",
			selection: Selection{Name: "unknown"},
			wantErr:   "unknown skill",
		},
		{
			name:      "invalid lock file",
			selection: Selection{All: true},
			setup: func(t *testing.T, root *os.Root) {
				t.Helper()

				dir := filepath.Dir(lockFilePath)
				if err := root.MkdirAll(dir, 0o750); err != nil {
					t.Fatal(err)
				}

				data := []byte("invalid JSON")

				err := root.WriteFile(lockFilePath, data, 0o600)
				if err != nil {
					t.Fatal(err)
				}
			},
			wantErr: "parsing lock file",
		},
		{
			name:         "download failure",
			selection:    Selection{All: true},
			status:       http.StatusNotFound,
			wantRequests: 1,
			wantErr:      "downloading skills archive",
		},
		{
			name:         "invalid archive",
			selection:    Selection{All: true},
			status:       http.StatusOK,
			archive:      []byte("invalid archive"),
			wantRequests: 1,
			wantErr:      "opening gzip archive",
		},
		{
			name:      "checksum mismatch during repair",
			selection: Selection{All: true},
			archive:   modifiedArchive,
			status:    http.StatusOK,
			setup: func(t *testing.T, root *os.Root) {
				t.Helper()

				setupLockedSkill(t, root, skill)

				dir := filepath.Join(claudeDir, skill.Name)
				if err := root.RemoveAll(dir); err != nil {
					t.Fatal(err)
				}
			},
			wantRequests: 1,
			wantErr:      "checksum mismatch",
		},
		{
			name:         "lock file failure triggers rollback",
			selection:    Selection{All: true},
			archive:      archive,
			status:       http.StatusOK,
			failSave:     true,
			wantRequests: 1,
			wantErr:      "replacing lock file",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			root := newTestRoot(t)

			if tt.setup != nil {
				tt.setup(t, root)
			}

			before := readStage(t, root)

			var onRequest func()

			if tt.failSave {
				onRequest = func() {
					if err := root.MkdirAll(lockFilePath, 0o750); err != nil {
						t.Fatal(err)
					}
				}
			}

			client := newInstallClient(
				t,
				tt.archive,
				tt.status,
				tt.wantRequests,
				onRequest,
			)

			got, err := Install(
				t.Context(),
				root,
				client,
				catalog,
				tt.selection,
			)

			if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
				t.Fatalf("expected error %q, got %v", tt.wantErr, err)
			}

			if got != nil {
				t.Errorf("expected nil results, got %+v", got)
			}

			assertNoStagingDir(t, root)

			after := readStage(t, root)

			if !maps.Equal(before, after) {
				t.Errorf("repository files changed: got %v, want %v",
					after, before)
			}

			if tt.failSave {
				for _, dir := range []string{agentsDir, claudeDir} {
					path := filepath.Join(dir, skill.Name)

					_, err := root.Lstat(path)
					if !errors.Is(err, os.ErrNotExist) {
						t.Errorf("skill directory remains at %q", path)
					}
				}
			}
		})
	}
}
