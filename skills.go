package main

import (
	"fmt"
	"io"
	"os"
	"text/tabwriter"

	"github.com/cli/go-gh/v2/pkg/api"

	"github.com/shoald/gh-shoald/internal/skills"
)

const skillsUsage = `Manage Shoald agent skills.

Usage:
  gh shoald skills <command> [flags]

Commands:
  list      List available skills and their installation status
  install   Install skills in the current repository
  update    Update installed skills in the current repository
  remove    Remove installed skills from the current repository
  help      Show this help

Examples:
  gh shoald skills list
  gh shoald skills install write-commit-message
  gh shoald skills install --category git
  gh shoald skills install --all
  gh shoald skills update write-commit-message
  gh shoald skills update --category git
  gh shoald skills update --all
  gh shoald skills remove write-commit-message
  gh shoald skills remove --category git
  gh shoald skills remove --all
`

func runSkills(args []string) error {
	if len(args) == 0 {
		fmt.Print(skillsUsage)
		return nil
	}

	switch args[0] {
	case "list":
		return runSkillsList(args[1:])
	case "install":
		return runSkillsInstall(args[1:])
	case "update":
		return runSkillsUpdate(args[1:])
	case "remove":
		return runSkillsRemove(args[1:])
	case "help", "h", "-h", "--help":
		fmt.Print(skillsUsage)
		return nil
	default:
		return fmt.Errorf(
			"unknown skills command %q\n\n%s",
			args[0],
			skillsUsage,
		)
	}
}

func runSkillsList(args []string) error {
	if len(args) == 1 && (args[0] == "--help" || args[0] == "-h") {
		fmt.Print(skillsUsage)
		return nil
	}

	if len(args) != 0 {
		return fmt.Errorf("skills list does not accept arguments")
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

	entries, err := skills.List(root, catalog)
	if err != nil {
		return fmt.Errorf("listing skills: %w", err)
	}

	return printSkills(os.Stdout, entries)
}

func printSkills(out io.Writer, entries []skills.ListEntry) error {
	if len(entries) == 0 {
		_, err := fmt.Fprintln(out, "No skills found.")
		return err
	}

	w := tabwriter.NewWriter(out, 0, 0, 2, ' ', 0)

	const header = "CATEGORY\tSKILL\t.AGENTS\t.CLAUDE\tUPDATE"
	if _, err := fmt.Fprintln(w, header); err != nil {
		return err
	}

	for _, entry := range entries {
		update := "-"

		switch {
		case !entry.InCatalog:
			update = "removed upstream"
		case entry.State.UpdateAvailable:
			update = "available"
		}

		if _, err := fmt.Fprintf(
			w,
			"%s\t%s\t%s\t%s\t%s\n",
			entry.Skill.Category,
			entry.Skill.Name,
			entry.State.Agents,
			entry.State.Claude,
			update,
		); err != nil {
			return err
		}
	}

	return w.Flush()
}
