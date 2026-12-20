package main

import (
	"flag"
	"fmt"
	"io"
	"os"

	"github.com/cli/go-gh/v2/pkg/api"
)

const usage = `Team tools for the Shoald GitHub org.

Usage:
  gh shoald <command> [flags]

Commands:
  new [--template=base|go|web] <name>   Create a repo from a template
  skills <command>                      Manage Shoald agent skills
  help                                  Show this help

Examples:
  gh shoald new repo-name
  gh shoald new --template=go repo-name
  gh shoald new --template=web repo-name
  gh shoald skills list
  gh shoald skills install write-commit-message
  gh shoald skills update --all
  gh shoald skills remove write-commit-message
`

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
}

func run(args []string) error {
	if len(args) == 0 {
		fmt.Print(usage)
		return nil
	}

	switch args[0] {
	case "new":
		return runNew(args[1:])
	case "skills":
		return runSkills(args[1:])
	case "help", "h", "-h", "--help":
		fmt.Print(usage)
		return nil
	default:
		return fmt.Errorf("unknown command %q\n\n%s", args[0], usage)
	}
}

func runNew(args []string) error {
	fs := flag.NewFlagSet("new", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	template := fs.String("template", "base", "template to use: base, go, or web")

	if err := fs.Parse(args); err != nil {
		return err
	}

	switch *template {
	case "base", "go", "web":
	default:
		return fmt.Errorf("unknown template %q, use base, go, or web", *template)
	}

	names := fs.Args()
	if len(names) != 1 {
		return fmt.Errorf("new needs exactly one repo name, after any flags\n\n%s", usage)
	}

	name := names[0]

	client, err := api.DefaultRESTClient()
	if err != nil {
		return err
	}

	if err := createFromTemplate(client, *template, name); err != nil {
		return fmt.Errorf("creating repo: %w", err)
	}
	if err := applySettings(client, name); err != nil {
		return fmt.Errorf("applying settings: %w", err)
	}
	if err := waitForRepo(client, name); err != nil {
		return err
	}
	if err := cloneRepo(name); err != nil {
		return fmt.Errorf("cloning repo: %w", err)
	}
	if err := fillPlaceholders(name, name); err != nil {
		return fmt.Errorf("filling placeholders in project files: %w", err)
	}
	if err := commitRepoName(name); err != nil {
		return err
	}
	fmt.Printf("Created %s/%s from template-%s\n", org, name, *template)
	fmt.Printf("https://github.com/%s/%s\n", org, name)

	return nil
}
