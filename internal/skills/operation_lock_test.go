package skills

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func closeTestHandle(t *testing.T, handle io.Closer) {
	t.Helper()
	if err := handle.Close(); err != nil {
		t.Error(err)
	}
}

func TestRepositoryLock(t *testing.T) {
	root := newTestRoot(t)
	other := newTestRoot(t)

	guard, err := lockRepository(t.Context(), root)
	if err != nil {
		t.Fatal(err)
	}
	defer closeTestHandle(t, guard)

	same, err := os.OpenRoot(root.Name())
	if err != nil {
		t.Fatal(err)
	}
	defer closeTestHandle(t, same)

	if second, err := lockRepository(t.Context(), same); err == nil {
		closeTestHandle(t, second)
		t.Fatal("acquired a second lock on the same repository")
	} else if !errors.Is(err, errRepositoryBusy) {
		t.Fatal(err)
	}

	independent, err := lockRepository(t.Context(), other)
	if err != nil {
		t.Fatal(err)
	}
	defer closeTestHandle(t, independent)

	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := lockRepository(ctx, root); !errors.Is(err, context.Canceled) {
		t.Fatalf("expected cancellation, got %v", err)
	}
}

func TestSkillWritersLockBeforeReading(t *testing.T) {
	root := newTestRoot(t)
	catalog := &Catalog{}
	all := Selection{All: true}

	if err := root.MkdirAll(filepath.Dir(lockFilePath), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := root.WriteFile(lockFilePath, []byte("invalid"), 0o600); err != nil {
		t.Fatal(err)
	}

	tests := []struct {
		name string
		run  func() error
	}{
		{"install", func() error {
			_, err := Install(t.Context(), root, nil, catalog, all)
			return err
		}},
		{"update", func() error {
			_, err := Update(t.Context(), root, nil, catalog, all)
			return err
		}},
		{"remove", func() error {
			_, err := Remove(t.Context(), root, all)
			return err
		}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			guard, err := lockRepository(t.Context(), root)
			if err != nil {
				t.Fatal(err)
			}
			err = tt.run()
			if closeErr := guard.Close(); closeErr != nil {
				t.Fatal(closeErr)
			}
			if !errors.Is(err, errRepositoryBusy) {
				t.Fatalf("expected a busy repository, got %v", err)
			}

			var syntaxErr *json.SyntaxError
			if err := tt.run(); !errors.As(err, &syntaxErr) {
				t.Fatalf("expected an invalid lock file, got %v", err)
			}
			retry, err := lockRepository(t.Context(), root)
			if err != nil {
				t.Fatal(err)
			}
			defer closeTestHandle(t, retry)
		})
	}
}

func TestRepositoryLockAcrossProcesses(t *testing.T) {
	const childRoot = "SHOALD_TEST_LOCK_ROOT"
	if path := os.Getenv(childRoot); path != "" {
		root, err := os.OpenRoot(path)
		if err != nil {
			t.Fatal(err)
		}
		defer closeTestHandle(t, root)
		guard, err := lockRepository(t.Context(), root)
		if err == nil {
			closeTestHandle(t, guard)
			t.Fatal("the child process acquired the parent's lock")
		}
		if !errors.Is(err, errRepositoryBusy) {
			t.Fatal(err)
		}
		return
	}

	root := newTestRoot(t)
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}

	skill := Skill{Name: "review-code", Category: "git", TreeSHA: "aaa"}
	catalog := &Catalog{CommitSHA: "abc", Skills: []Skill{skill}}
	archive := createTestArchive(t, []archiveEntry{{
		name:    "repo-abc/skills/git/review-code/SKILL.md",
		content: "Review code\n",
	}})

	client := newInstallClient(t, archive, http.StatusOK, 1, func() {
		cmd := exec.CommandContext(
			t.Context(), exe, "-test.run=^TestRepositoryLockAcrossProcesses$",
		)
		cmd.Env = append(os.Environ(), childRoot+"="+root.Name())
		if output, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("checking child lock: %v\n%s", err, output)
		}
	})

	all := Selection{All: true}
	if _, err := Install(t.Context(), root, client, catalog, all); err != nil {
		t.Fatal(err)
	}
	results, err := Remove(t.Context(), root, all)
	if err != nil {
		t.Fatal(err)
	}
	if len(results) != 1 || results[0].Action != RemoveSkill {
		t.Fatalf("unexpected results after releasing the lock: %+v", results)
	}
}
