# gh-shoald

Team tools for the Shoald GitHub org, as a [gh](https://cli.github.com) extension.

## Install

You need `gh` logged in with your Shoald account, and `git`.

    gh extension install shoald/gh-shoald

To update later:

    gh extension upgrade shoald

## Usage

### New repos

    gh shoald new repo-name
    gh shoald new --template=go repo-name
    gh shoald new --template=web repo-name

`new` creates a private repo from a template, applies our repo settings, clones
it, and fills in the repo name. Flags go before the name.

Templates:

- [template-base](https://github.com/shoald/template-base), the default, for
  any repo
- [template-go](https://github.com/shoald/template-go) for Go services
- [template-web](https://github.com/shoald/template-web) for web apps

### Skills

    gh shoald skills list
    gh shoald skills install <skill>
    gh shoald skills install --category <category>
    gh shoald skills install --all
    gh shoald skills update --all
    gh shoald skills remove <skill>

`skills` manages the agent skills from
[agent-skills](https://github.com/shoald/agent-skills) in the current
repository. Run `gh shoald skills list` to see the available skills and their
categories. Each skill is copied to both `.agents/skills` and `.claude/skills`,
and `.shoald/skills.lock.json` records which version is installed. Commit these
folders and the lock file, so that the whole team uses the same skills. If you
change an installed skill, `update` and `remove` skip it, so that your changes
are not lost.

Run `gh shoald help` for all commands.## Getting started

### Requirements

- Go, at the version in `go.mod`
- golangci-lint
- make

### Run locally

Build and link your local copy:

    make build
    gh extension remove shoald
    gh extension install .

After this, `gh shoald` runs the binary in this folder. Run `make build` again
after each change.

Before you push, run the same checks as CI:

    make check

## Contributing

- [Writing commits](https://github.com/shoald/.github-private/blob/main/docs/commits.md)
- [Pull requests and code review](https://github.com/shoald/.github-private/blob/main/docs/pull-requests.md)
