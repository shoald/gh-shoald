package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"

	"github.com/cli/go-gh/v2/pkg/api"

	"github.com/shoald/gh-shoald/internal/skills"
)

const skillsUpdateUsage = `Update Shoald agent skills in the current repository.

Usage:
  gh shoald skills update <name>
  gh shoald skills update --category <category>
  gh shoald skills update --all

Flags:
  --category <category>   Update installed skills in a category
  --all                   Update all installed skills
  -h, --help              Show this help

Skills are updated in both .agents/skills and .claude/skills.
Skills with local changes are skipped.
Skills that have been removed upstream are preserved.
Missing copies are restored when an update is available.

Examples:
  gh shoald skills update write-commit-message
  gh shoald skills update --category git
  gh shoald skills update --all
`

func parseUpdateArgs(args []string) (skills.Selection, error) {
	return parseSkillSelection("skills update", args)
}

func runSkillsUpdate(args []string) error {
	selection, err := parseUpdateArgs(args)
	if errors.Is(err, flag.ErrHelp) {
		fmt.Print(skillsUpdateUsage)
		return nil
	}
	if err != nil {
		return fmt.Errorf("%w\n\n%s", err, skillsUpdateUsage)
	}

	root, err := openRepoRoot()
	if err != nil {
		return err
	}
	defer root.Close()

	client, err := api.DefaultRESTClient()
	if err != nil {
		return err
	}

	catalog, err := skills.FetchCatalog(client)
	if err != nil {
		return fmt.Errorf("fetching skill catalog: %w", err)
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()

	results, err := skills.Update(
		ctx,
		root,
		client,
		catalog,
		selection,
	)
	if err != nil {
		return fmt.Errorf("updating skills: %w", err)
	}

	return printUpdateResults(os.Stdout, os.Stderr, results)
}

func printUpdateResults(
	out, errOut io.Writer,
	results []skills.UpdateResult,
) error {
	if len(results) == 0 {
		_, err := fmt.Fprintln(out, "No installed skills found.")
		return err
	}

	for _, result := range results {
		name := result.Skill.Name
		w := out

		var message string

		switch result.Action {
		case skills.UpdateSkill:
			message = fmt.Sprintf("Updated %s", name)

		case skills.UpdateSkipCurrent:
			message = fmt.Sprintf(
				"Skipped %s (already up to date)",
				name,
			)

		case skills.UpdateSkipModified:
			w = errOut
			message = fmt.Sprintf(
				"Warning: skipped %s (locally modified)",
				name,
			)

		case skills.UpdateSkipMissing:
			w = errOut
			message = fmt.Sprintf(
				"Warning: skipped %s (missing installation)",
				name,
			)

		case skills.UpdateSkipRemoved:
			w = errOut
			message = fmt.Sprintf(
				"Warning: skipped %s (removed upstream)",
				name,
			)

		default:
			return fmt.Errorf(
				"unknown update action %q",
				result.Action,
			)
		}

		if _, err := fmt.Fprintln(w, message); err != nil {
			return err
		}
	}

	return nil
}
