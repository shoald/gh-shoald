package skills

import (
	"fmt"

	"github.com/cli/go-gh/v2/pkg/api"
)

/*
GET /repos/shoald/agent-skills/commits/main
GET /repos/shoald/agent-skills/git/trees/{tree_sha}?recursive=1
*/

const repository = "shoald/agent-skills"

type commitResponse struct {
	SHA    string `json:"sha"`
	Commit struct {
		Tree struct {
			SHA string `json:"sha"`
		} `json:"tree"`
	} `json:"commit"`
}

type treeResponse struct {
	Tree      []treeEntry `json:"tree"`
	Truncated bool        `json:"truncated"`
}

type treeEntry struct {
	Path string `json:"path"`
	Type string `json:"type"`
	Mode string `json:"mode"`
	SHA  string `json:"sha"`
}

func fetchCommit(client *api.RESTClient) (*commitResponse, error) {
	path := fmt.Sprintf("repos/%s/commits/main", repository)

	var resp commitResponse
	if err := client.Get(path, &resp); err != nil {
		return nil, fmt.Errorf("fetching latest commit: %w", err)
	}

	return &resp, nil
}

func fetchTree(client *api.RESTClient, treeSHA string) ([]treeEntry, error) {
	path := fmt.Sprintf(
		"repos/%s/git/trees/%s?recursive=1",
		repository,
		treeSHA,
	)

	var resp treeResponse
	if err := client.Get(path, &resp); err != nil {
		return nil, fmt.Errorf("fetching repository tree: %w", err)
	}

	if resp.Truncated {
		return nil, fmt.Errorf("repository tree is truncated")
	}

	return resp.Tree, nil
}
