package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"strings"

	"github.com/shoald/gh-shoald/internal/skills"
)

func parseSkillSelection(
	command string,
	args []string,
) (skills.Selection, error) {
	fs := flag.NewFlagSet(command, flag.ContinueOnError)
	fs.SetOutput(io.Discard)

	var selection skills.Selection

	fs.BoolVar(
		&selection.All,
		"all",
		false,
		"select all skills",
	)

	fs.Func("category", "select skills in a category", func(value string) error {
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
		return skills.Selection{}, fmt.Errorf(
			"%s accepts at most one skill name",
			command,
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
