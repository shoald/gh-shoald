package main

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

func fillPlaceholders(dir, name string) error {
	replacements := []struct {
		file, old, new string
	}{
		{"README.md", "# repo-name\n", "# " + name + "\n"},
		{"go.mod", "module github.com/" + org + "/repo-name\n", "module github.com/" + org + "/" + name + "\n"},
		{"package.json", `"name": "repo-name"`, `"name": "` + name + `"`},
	}

	for _, r := range replacements {
		path := filepath.Join(dir, r.file)

		info, err := os.Stat(path)
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			return err
		}

		data, err := os.ReadFile(path) //nolint:gosec // path is a fixed file in the repo we just cloned
		if err != nil {
			return err
		}

		updated := strings.Replace(string(data), r.old, r.new, 1)
		if err := os.WriteFile(path, []byte(updated), info.Mode().Perm()); err != nil { //nolint:gosec // same path as above
			return err
		}
	}

	return nil
}

func commitRepoName(dir string) error {
	steps := [][]string{
		{"add", "-A"},
		{"commit", "-m", "repo: fill in repo name placeholders"},
		{"push"},
	}

	for _, args := range steps {
		if err := git(dir, args...); err != nil {
			return fmt.Errorf("git %s: %w", args[0], err)
		}
	}

	return nil
}

func git(dir string, args ...string) error {
	cmd := exec.CommandContext(context.Background(), "git", append([]string{"-C", dir}, args...)...) //nolint:gosec // the command is always git, and its arguments come from our own code
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	return cmd.Run()
}

func openRepoRoot() (*os.Root, error) {
	cmd := exec.CommandContext(
		context.Background(),
		"git",
		"rev-parse",
		"--show-toplevel",
	)

	output, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("finding git repository root: %w", err)
	}

	dir := strings.TrimRight(string(output), "\r\n")

	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, fmt.Errorf("opening repository root: %w", err)
	}

	return root, nil
}
