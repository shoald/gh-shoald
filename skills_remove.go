package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"

	"github.com/shoald/gh-shoald/internal/skills"
)

const skillsRemoveUsage = `Remove Shoald agent skills from the current repository.

Usage:
  gh shoald skills remove <name>
  gh shoald skills remove --category <category>
  gh shoald skills remove --all

Flags:
  --category <category>   Remove installed skills in a category
  --all                   Remove all installed skills
  -h, --help              Show this help

Skills are removed from both .agents/skills and .claude/skills.
Skills with local changes are skipped.
Unmanaged skills are preserved.
Stale lock entries are removed when both copies are missing.

Examples:
  gh shoald skills remove write-commit-message
  gh shoald skills remove --category git
  gh shoald skills remove --all
`

func parseRemoveArgs(args []string) (skills.Selection, error) {
	return parseSkillSelection("skills remove", args)
}

func runSkillsRemove(args []string) error {
	selection, err := parseRemoveArgs(args)
	if errors.Is(err, flag.ErrHelp) {
		fmt.Print(skillsRemoveUsage)
		return nil
	}
	if err != nil {
		return fmt.Errorf("%w\n\n%s", err, skillsRemoveUsage)
	}

	root, err := openRepoRoot()
	if err != nil {
		return err
	}
	defer root.Close()

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()

	results, err := skills.Remove(ctx, root, selection)
	if err != nil {
		return fmt.Errorf("removing skills: %w", err)
	}

	return printRemoveResults(os.Stdout, os.Stderr, results)
}

func printRemoveResults(
	out, errOut io.Writer,
	results []skills.RemoveResult,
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
		case skills.RemoveSkill:
			message = fmt.Sprintf("Removed %s", name)

		case skills.RemoveLockEntry:
			message = fmt.Sprintf(
				"Removed stale lock entry for %s",
				name,
			)

		case skills.RemoveSkipModified:
			w = errOut
			message = fmt.Sprintf(
				"Warning: skipped %s (locally modified)",
				name,
			)

		default:
			return fmt.Errorf(
				"unknown remove action %q",
				result.Action,
			)
		}

		if _, err := fmt.Fprintln(w, message); err != nil {
			return err
		}
	}

	return nil
}
