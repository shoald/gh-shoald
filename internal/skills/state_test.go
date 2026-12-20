package skills

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func testLockedSkill(t *testing.T, root *os.Root) LockedSkill {
	t.Helper()

	createTestSkill(t, root, "source")

	checksum, err := skillChecksum(root, "source")
	if err != nil {
		t.Fatal(err)
	}

	return LockedSkill{
		Category: "git",
		TreeSHA:  "aaa",
		Checksum: checksum,
	}
}

func TestInspectInstallation(t *testing.T) {
	tests := []struct {
		name     string
		managed  bool
		exists   bool
		modified bool
		want     InstallationStatus
	}{
		{
			name: "not installed",
			want: NotInstalled,
		},
		{
			name:    "missing installation",
			managed: true,
			want:    Missing,
		},
		{
			name:   "unmanaged installation",
			exists: true,
			want:   Unmanaged,
		},
		{
			name:    "installed",
			managed: true,
			exists:  true,
			want:    Installed,
		},
		{
			name:     "modified installation",
			managed:  true,
			exists:   true,
			modified: true,
			want:     Modified,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			root := newTestRoot(t)
			locked := testLockedSkill(t, root)

			if tt.exists {
				createTestSkill(t, root, "skill")
			}

			if tt.modified {
				err := root.WriteFile(
					"skill/SKILL.md",
					[]byte("Modified content\n"),
					0o600,
				)
				if err != nil {
					t.Fatal(err)
				}
			}

			got, err := inspectInstallation(
				root,
				"skill",
				locked,
				tt.managed,
			)
			if err != nil {
				t.Fatal(err)
			}

			if got != tt.want {
				t.Errorf("got %q, want %q", got, tt.want)
			}
		})
	}
}

func setupInstallation(
	t *testing.T,
	root *os.Root,
	dir string,
	status InstallationStatus,
) {
	t.Helper()

	switch status {
	case NotInstalled, Missing:
		return

	case Installed, Unmanaged:
		createTestSkill(t, root, dir)

	case Modified:
		createTestSkill(t, root, dir)

		path := filepath.Join(dir, "SKILL.md")
		data := []byte("Modified content\n")

		if err := root.WriteFile(path, data, 0o600); err != nil {
			t.Fatal(err)
		}

	default:
		t.Fatalf("unknown installation status: %q", status)
	}
}

func TestInspectSkill(t *testing.T) {
	unmanaged := []InstallationStatus{
		NotInstalled,
		Unmanaged,
	}

	managed := []InstallationStatus{
		Installed,
		Modified,
		Missing,
	}

	tests := []struct {
		name       string
		managed    bool
		remoteSHA  string
		statuses   []InstallationStatus
		wantUpdate bool
	}{
		{
			name:      "without lock entry",
			remoteSHA: "aaa",
			statuses:  unmanaged,
		},
		{
			name:      "up to date",
			managed:   true,
			remoteSHA: "aaa",
			statuses:  managed,
		},
		{
			name:       "update available",
			managed:    true,
			remoteSHA:  "bbb",
			statuses:   managed,
			wantUpdate: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			for _, agents := range tt.statuses {
				for _, claude := range tt.statuses {
					name := string(agents) + "/" + string(claude)

					t.Run(name, func(t *testing.T) {
						root := newTestRoot(t)
						lock := newLockFile()

						skill := Skill{
							Name:     "review-code",
							Category: "git",
							TreeSHA:  tt.remoteSHA,
						}

						if tt.managed {
							lock.Skills[skill.Name] = testLockedSkill(t, root)
						}

						agentsPath := filepath.Join(agentsDir, skill.Name)
						claudePath := filepath.Join(claudeDir, skill.Name)

						setupInstallation(t, root, agentsPath, agents)
						setupInstallation(t, root, claudePath, claude)

						got, err := inspectSkill(root, skill, lock)
						if err != nil {
							t.Fatal(err)
						}

						want := SkillState{
							Agents:          agents,
							Claude:          claude,
							UpdateAvailable: tt.wantUpdate,
						}

						if *got != want {
							t.Errorf("got %+v, want %+v", *got, want)
						}
					})
				}
			}
		})
	}
}

func TestInspectSkillInvalidDirectory(t *testing.T) {
	for _, dir := range []string{agentsDir, claudeDir} {
		t.Run(dir, func(t *testing.T) {
			root := newTestRoot(t)
			lock := newLockFile()

			skill := Skill{
				Name:     "review-code",
				Category: "git",
				TreeSHA:  "aaa",
			}

			lock.Skills[skill.Name] = testLockedSkill(t, root)

			if err := root.MkdirAll(dir, 0o750); err != nil {
				t.Fatal(err)
			}

			path := filepath.Join(dir, skill.Name)
			if err := root.WriteFile(path, []byte("test"), 0o600); err != nil {
				t.Fatal(err)
			}

			_, err := inspectSkill(root, skill, lock)
			if err == nil || !strings.Contains(err.Error(), "expected a directory") {
				t.Fatalf("expected directory error, got %v", err)
			}
		})
	}
}
