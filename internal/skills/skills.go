package skills

import "path"

/* example
Skill{
    Name:     "write-commit-message",
    Category: "git",
    TreeSHA:  "163ddc8c2f80b26b140d669558ac5c0232688209",
}
*/

type Skill struct {
	Name     string
	Category string
	TreeSHA  string
}

func (s *Skill) Path() string {
	return path.Join("skills", s.Category, s.Name)
}
