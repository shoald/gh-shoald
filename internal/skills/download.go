package skills

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"

	"github.com/cli/go-gh/v2/pkg/api"
)

const (
	maxFileSize    = 10 << 20
	maxArchiveSize = 100 << 20
)

type extractionLimits struct {
	file    int64
	archive int64
	total   int64
}

func downloadSkills(
	ctx context.Context,
	client *api.RESTClient,
	commitSHA string,
	selected []Skill,
	stage *os.Root,
) error {
	if len(selected) == 0 {
		return nil
	}

	if commitSHA == "" {
		return errors.New("missing catalog commit SHA")
	}

	path := fmt.Sprintf(
		"repos/%s/tarball/%s",
		repository,
		url.PathEscape(commitSHA),
	)

	resp, err := client.RequestWithContext(ctx, http.MethodGet, path, nil)
	if err != nil {
		return fmt.Errorf("downloading skills archive: %w", err)
	}
	defer resp.Body.Close()

	return extractSkills(resp.Body, selected, stage)
}

func extractSkills(
	r io.Reader,
	selected []Skill,
	stage *os.Root,
) error {
	return extractSkillsWithLimits(r, selected, stage, extractionLimits{
		file:    maxFileSize,
		archive: maxArchiveSize,
		total:   maxArchiveSize,
	})
}

func extractSkillsWithLimits(
	r io.Reader,
	selected []Skill,
	stage *os.Root,
	limits extractionLimits,
) error {
	gz, err := gzip.NewReader(r)
	if err != nil {
		return fmt.Errorf("opening gzip archive: %w", err)
	}
	defer gz.Close()

	limited := &io.LimitedReader{
		R: gz,
		N: limits.archive + 1,
	}

	tr := tar.NewReader(limited)

	wanted := make(map[string]bool, len(selected))

	for _, skill := range selected {
		wanted[skill.Path()] = false
	}

	var extracted int64

	for {
		header, err := tr.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return fmt.Errorf("reading tar archive: %w", err)
		}

		if header.Typeflag == tar.TypeDir {
			continue
		}

		if !fs.ValidPath(header.Name) {
			return fmt.Errorf("invalid archive path %q", header.Name)
		}

		parts := strings.SplitN(header.Name, "/", 5)
		if len(parts) != 5 || parts[1] != "skills" {
			continue
		}

		skillPath := strings.Join(parts[1:4], "/")

		if _, ok := wanted[skillPath]; !ok {
			continue
		}

		if header.Typeflag != tar.TypeReg {
			return fmt.Errorf("unsupported file type at %q", header.Name)
		}

		if header.Size < 0 || header.Size > limits.file {
			return fmt.Errorf("invalid file size for %q", header.Name)
		}

		extracted += header.Size
		if extracted > limits.total {
			return errors.New("extracted files exceed size limit")
		}

		dest, err := filepath.Localize(parts[3] + "/" + parts[4])
		if err != nil {
			return fmt.Errorf("invalid destination path: %w", err)
		}

		if err := extractFile(stage, dest, header, tr); err != nil {
			return err
		}

		if parts[4] == "SKILL.md" {
			wanted[skillPath] = true
		}
	}

	if _, err := io.Copy(io.Discard, limited); err != nil {
		return fmt.Errorf("finishing gzip archive: %w", err)
	}

	if limited.N == 0 {
		return errors.New("archive exceeds size limit")
	}

	for _, skill := range selected {
		if !wanted[skill.Path()] {
			return fmt.Errorf("missing SKILL.md for %q", skill.Name)
		}
	}

	return nil
}

func extractFile(
	stage *os.Root,
	dest string,
	header *tar.Header,
	r io.Reader,
) error {
	dir := filepath.Dir(dest)

	if err := stage.MkdirAll(dir, 0o750); err != nil {
		return fmt.Errorf("creating directory %q: %w", dir, err)
	}

	mode := os.FileMode(0o600)

	if header.Mode&0o111 != 0 {
		mode = 0o700
	}

	flags := os.O_WRONLY | os.O_CREATE | os.O_EXCL

	f, err := stage.OpenFile(dest, flags, mode)
	if err != nil {
		return fmt.Errorf("creating file %q: %w", dest, err)
	}

	if _, err := io.CopyN(f, r, header.Size); err != nil {
		_ = f.Close()
		return fmt.Errorf("extracting file %q: %w", dest, err)
	}

	if err := f.Close(); err != nil {
		return fmt.Errorf("closing file %q: %w", dest, err)
	}

	return nil
}
