package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"strings"

	"github.com/cli/go-gh/v2/pkg/api"

	"github.com/shoald/gh-shoald/internal/skills"
)

const skillsInstallUsage = `Install Shoald agent skills in the current repository.

Usage:
  gh shoald skills install <name>
  gh shoald skills install --category <category>
  gh shoald skills install --all

Flags:
  --category <category>   Install all skills in a category
  --all                   Install all available skills
  -h, --help              Show this help

Skills are installed in both .agents/skills and .claude/skills.
Existing installations with local changes are preserved.
Unmanaged skills are skipped.

Examples:
  gh shoald skills install write-commit-message
  gh shoald skills install --category git
  gh shoald skills install --all
`

func parseInstallArgs(args []string) (skills.Selection, error) {
	fs := flag.NewFlagSet("skills install", flag.ContinueOnError)
	fs.SetOutput(io.Discard)

	var selection skills.Selection

	fs.BoolVar(
		&selection.All,
		"all",
		false,
		"install all available skills",
	)

	fs.Func("category", "install skills in a category", func(value string) error {
		if selection.Category != "" {
			return errors.New("specify --category only once")
		}

		if strings.TrimSpace(value) == "" || strings.HasPrefix(value, "-") {
			return errors.New("specify a valid category")
		}

		selection.Category = value
		return nil
	})

	if err := fs.Parse(args); err != nil {
		return skills.Selection{}, err
	}

	if fs.NArg() > 1 {
		return skills.Selection{}, errors.New(
			"skills install accepts at most one skill name",
		)
	}

	if fs.NArg() == 1 {
		selection.Name = fs.Arg(0)
	}

	if err := selection.Validate(); err != nil {
		return skills.Selection{}, err
	}

	return selection, nil
}

func runSkillsInstall(args []string) error {
	selection, err := parseInstallArgs(args)
	if errors.Is(err, flag.ErrHelp) {
		fmt.Print(skillsInstallUsage)
		return nil
	}
	if err != nil {
		return fmt.Errorf("%w\n\n%s", err, skillsInstallUsage)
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

	results, err := skills.Install(
		ctx,
		root,
		client,
		catalog,
		selection,
	)
	if err != nil {
		return fmt.Errorf("installing skills: %w", err)
	}

	return printInstallResults(os.Stdout, os.Stderr, results)
}

func printInstallResults(
	out, errOut io.Writer,
	results []skills.InstallResult,
) error {
	if len(results) == 0 {
		_, err := fmt.Fprintln(out, "No skills found.")
		return err
	}

	for _, result := range results {
		name := result.Skill.Name
		w := out

		var message string

		switch result.Action {
		case skills.InstallNew:
			message = fmt.Sprintf("Installed %s", name)

		case skills.RepairMissing:
			message = fmt.Sprintf("Repaired %s", name)

		case skills.SkipInstalled:
			message = fmt.Sprintf(
				"Skipped %s (already installed)",
				name,
			)

		case skills.SkipModified:
			w = errOut
			message = fmt.Sprintf(
				"Warning: skipped %s (locally modified)",
				name,
			)

		case skills.SkipUnmanaged:
			w = errOut
			message = fmt.Sprintf(
				"Warning: skipped %s (unmanaged)",
				name,
			)

		case skills.SkipNeedsUpdate:
			w = errOut
			message = fmt.Sprintf(
				"Warning: skipped %s (an update is required)",
				name,
			)

		default:
			return fmt.Errorf(
				"unknown install action %q",
				result.Action,
			)
		}

		if _, err := fmt.Fprintln(w, message); err != nil {
			return err
		}
	}

	return nil
}
