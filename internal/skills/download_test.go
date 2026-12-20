package skills

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"io"
	"io/fs"
	"maps"
	"net/http"
	"os"
	"runtime"
	"strings"
	"testing"

	"github.com/cli/go-gh/v2/pkg/api"
)

type archiveEntry struct {
	name     string
	content  string
	mode     int64
	typeflag byte
	linkname string
}

func createTestArchive(t *testing.T, entries []archiveEntry) []byte {
	t.Helper()

	var buf bytes.Buffer

	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)

	for _, entry := range entries {
		header := &tar.Header{
			Name:     entry.name,
			Size:     int64(len(entry.content)),
			Mode:     entry.mode,
			Typeflag: entry.typeflag,
			Linkname: entry.linkname,
		}

		if header.Mode == 0 {
			header.Mode = 0o644
		}

		if header.Typeflag == 0 {
			header.Typeflag = tar.TypeReg
		}

		if err := tw.WriteHeader(header); err != nil {
			t.Fatal(err)
		}

		if _, err := io.WriteString(tw, entry.content); err != nil {
			t.Fatal(err)
		}
	}

	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}

	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}

	return buf.Bytes()
}

func readStage(t *testing.T, root *os.Root) map[string]string {
	t.Helper()

	files := make(map[string]string)
	fsys := root.FS()

	err := fs.WalkDir(fsys, ".", func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}

		if d.IsDir() {
			return nil
		}

		if !d.Type().IsRegular() {
			t.Fatalf("unexpected file type at %q", path)
		}

		data, err := fs.ReadFile(fsys, path)
		if err != nil {
			return err
		}

		files[path] = string(data)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}

	return files
}

func TestExtractSkills(t *testing.T) {
	reviewCode := Skill{
		Name:     "review-code",
		Category: "git",
	}

	writeADR := Skill{
		Name:     "write-adr",
		Category: "docs",
	}

	archive := createTestArchive(t, []archiveEntry{
		{
			name:    "repo-abc/README.md",
			content: "Repository README",
		},
		{
			name:    "repo-abc/skills/git/review-code/SKILL.md",
			content: "Review code",
		},
		{
			name:    "repo-abc/skills/git/review-code/references/example.md",
			content: "Example",
		},
		{
			name:    "repo-abc/skills/docs/write-adr/SKILL.md",
			content: "Write ADR",
		},
	})

	tests := []struct {
		name     string
		selected []Skill
		want     map[string]string
	}{
		{
			name:     "single skill with nested resources",
			selected: []Skill{reviewCode},
			want: map[string]string{
				"review-code/SKILL.md":              "Review code",
				"review-code/references/example.md": "Example",
			},
		},
		{
			name:     "ignore unselected skills",
			selected: []Skill{writeADR},
			want: map[string]string{
				"write-adr/SKILL.md": "Write ADR",
			},
		},
		{
			name:     "multiple skills",
			selected: []Skill{reviewCode, writeADR},
			want: map[string]string{
				"review-code/SKILL.md":              "Review code",
				"review-code/references/example.md": "Example",
				"write-adr/SKILL.md":                "Write ADR",
			},
		},
		{
			name: "empty selection",
			want: map[string]string{},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			stage := newTestRoot(t)
			r := bytes.NewReader(archive)

			if err := extractSkills(r, tt.selected, stage); err != nil {
				t.Fatal(err)
			}

			got := readStage(t, stage)

			if !maps.Equal(got, tt.want) {
				t.Errorf("got %v, want %v", got, tt.want)
			}
		})
	}
}

func TestExtractSkillsErrors(t *testing.T) {
	selected := []Skill{
		{Name: "review-code", Category: "git"},
	}

	const dir = "repo-abc/skills/git/review-code/"

	tests := []struct {
		name    string
		entries []archiveEntry
		wantErr string
	}{
		{
			name:    "empty archive",
			wantErr: "missing SKILL.md",
		},
		{
			name: "missing SKILL.md",
			entries: []archiveEntry{
				{name: dir + "README.md", content: "Example"},
			},
			wantErr: "missing SKILL.md",
		},
		{
			name: "path traversal",
			entries: []archiveEntry{
				{name: dir + "../outside.md", content: "Example"},
			},
			wantErr: "invalid archive path",
		},
		{
			name: "symlink",
			entries: []archiveEntry{
				{
					name:     dir + "SKILL.md",
					typeflag: tar.TypeSymlink,
					linkname: "target.md",
				},
			},
			wantErr: "unsupported file type",
		},
		{
			name: "hard link",
			entries: []archiveEntry{
				{
					name:     dir + "SKILL.md",
					typeflag: tar.TypeLink,
					linkname: "target.md",
				},
			},
			wantErr: "unsupported file type",
		},
		{
			name: "duplicate file",
			entries: []archiveEntry{
				{name: dir + "SKILL.md", content: "First"},
				{name: dir + "SKILL.md", content: "Second"},
			},
			wantErr: "creating file",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			stage := newTestRoot(t)
			archive := createTestArchive(t, tt.entries)

			err := extractSkills(bytes.NewReader(archive), selected, stage)

			if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
				t.Fatalf("got error %v, want %q", err, tt.wantErr)
			}
		})
	}
}

func TestExtractSkillsCorruptedArchive(t *testing.T) {
	selected := []Skill{
		{Name: "review-code", Category: "git"},
	}

	archive := createTestArchive(t, []archiveEntry{
		{
			name:    "repo-abc/skills/git/review-code/SKILL.md",
			content: "Review code",
		},
	})

	corrupted := bytes.Clone(archive)
	corrupted[len(corrupted)-1] ^= 0xff

	tests := []struct {
		name string
		data []byte
	}{
		{
			name: "invalid gzip",
			data: []byte("invalid archive"),
		},
		{
			name: "truncated archive",
			data: archive[:len(archive)-4],
		},
		{
			name: "invalid gzip checksum or size",
			data: corrupted,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			stage := newTestRoot(t)

			err := extractSkills(bytes.NewReader(tt.data), selected, stage)
			if err == nil {
				t.Fatal("expected an archive error")
			}
		})
	}
}

func TestExtractFilePermissions(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows does not support Unix permission bits")
	}

	tests := []struct {
		name string
		mode int64
		want os.FileMode
	}{
		{
			name: "regular file",
			mode: 0o644,
			want: 0o600,
		},
		{
			name: "private file",
			mode: 0o600,
			want: 0o600,
		},
		{
			name: "executable file",
			mode: 0o755,
			want: 0o700,
		},
		{
			name: "all permissions",
			mode: 0o777,
			want: 0o700,
		},
		{
			name: "group executable",
			mode: 0o654,
			want: 0o700,
		},
		{
			name: "other executable",
			mode: 0o645,
			want: 0o700,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			stage := newTestRoot(t)

			const content = "example"
			const dest = "review-code/scripts/example.sh"

			header := &tar.Header{
				Name: dest,
				Mode: tt.mode,
				Size: int64(len(content)),
			}

			r := strings.NewReader(content)

			if err := extractFile(stage, dest, header, r); err != nil {
				t.Fatal(err)
			}

			info, err := stage.Stat(dest)
			if err != nil {
				t.Fatal(err)
			}

			if got := info.Mode().Perm(); got != tt.want {
				t.Errorf("got %04o, want %04o", got, tt.want)
			}
		})
	}
}

func TestExtractSkillsSizeLimits(t *testing.T) {
	selected := []Skill{
		{Name: "review-code", Category: "git"},
	}

	const dir = "repo-abc/skills/git/review-code/"

	archive := createTestArchive(t, []archiveEntry{
		{
			name:    dir + "SKILL.md",
			content: strings.Repeat("a", 10),
		},
		{
			name:    dir + "references/example.md",
			content: strings.Repeat("b", 10),
		},
	})

	gz, err := gzip.NewReader(bytes.NewReader(archive))
	if err != nil {
		t.Fatal(err)
	}

	limited := io.LimitReader(gz, maxArchiveSize+1)
	archiveSize, err := io.Copy(io.Discard, limited)
	if err != nil {
		t.Fatal(err)
	}
	if archiveSize > maxArchiveSize {
		t.Fatal("test archive exceeds the size limit")
	}

	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}

	tests := []struct {
		name    string
		limits  extractionLimits
		wantErr string
	}{
		{
			name: "within limits",
			limits: extractionLimits{
				file:    100,
				archive: archiveSize + 100,
				total:   100,
			},
		},
		{
			name: "exactly at limits",
			limits: extractionLimits{
				file:    10,
				archive: archiveSize,
				total:   20,
			},
		},
		{
			name: "single file exceeds limit",
			limits: extractionLimits{
				file:    9,
				archive: archiveSize,
				total:   100,
			},
			wantErr: "invalid file size",
		},
		{
			name: "extracted files exceed total limit",
			limits: extractionLimits{
				file:    10,
				archive: archiveSize,
				total:   19,
			},
			wantErr: "extracted files exceed size limit",
		},
		{
			name: "archive exceeds decompressed size limit",
			limits: extractionLimits{
				file:    10,
				archive: archiveSize - 1,
				total:   20,
			},
			wantErr: "archive exceeds size limit",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			stage := newTestRoot(t)

			err := extractSkillsWithLimits(
				bytes.NewReader(archive),
				selected,
				stage,
				tt.limits,
			)

			if tt.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
					t.Fatalf("got error %v, want %q", err, tt.wantErr)
				}
				return
			}

			if err != nil {
				t.Fatal(err)
			}
		})
	}
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) {
	return f(r)
}

func TestDownloadSkills(t *testing.T) {
	selected := []Skill{
		{Name: "review-code", Category: "git"},
	}

	archive := createTestArchive(t, []archiveEntry{
		{
			name:    "repo-abc/skills/git/review-code/SKILL.md",
			content: "Review code",
		},
	})

	tests := []struct {
		name         string
		commitSHA    string
		selected     []Skill
		status       int
		wantRequests int
		wantErr      string
	}{
		{
			name:         "successful download",
			commitSHA:    "abc",
			selected:     selected,
			status:       http.StatusOK,
			wantRequests: 1,
		},
		{
			name:      "empty selection",
			commitSHA: "abc",
		},
		{
			name:     "missing commit SHA",
			selected: selected,
			wantErr:  "missing catalog commit SHA",
		},
		{
			name:         "repository not found",
			commitSHA:    "abc",
			selected:     selected,
			status:       http.StatusNotFound,
			wantRequests: 1,
			wantErr:      "downloading skills archive",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			stage := newTestRoot(t)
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

				return &http.Response{
					StatusCode: tt.status,
					Status:     http.StatusText(tt.status),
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

			err = downloadSkills(
				t.Context(),
				client,
				tt.commitSHA,
				tt.selected,
				stage,
			)

			if requests != tt.wantRequests {
				t.Errorf("got %d requests, want %d", requests, tt.wantRequests)
			}

			if tt.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
					t.Fatalf("got error %v, want %q", err, tt.wantErr)
				}
				return
			}

			if err != nil {
				t.Fatal(err)
			}

			if len(tt.selected) > 0 {
				files := readStage(t, stage)

				if files["review-code/SKILL.md"] != "Review code" {
					t.Error("expected skill content was not extracted")
				}
			}
		})
	}
}
