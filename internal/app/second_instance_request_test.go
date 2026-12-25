package app

import (
	"path/filepath"
	"testing"
)

func TestSecondInstanceRequestKeepsProjectAndUpdateRequests(t *testing.T) {
	cwd := filepath.Join(t.TempDir(), "working tree")
	project := filepath.Join("projects", "my project")

	gotProject, check := secondInstanceRequest([]string{"--project", project, "--check-update"}, cwd)
	if want := filepath.Join(cwd, project); gotProject != want {
		t.Fatalf("project = %q, want %q", gotProject, want)
	}
	if !check {
		t.Fatal("second-instance update request was lost after the project argument")
	}

	gotProject, check = secondInstanceRequest([]string{"--check-update", "-project", project}, cwd)
	if want := filepath.Join(cwd, project); gotProject != want {
		t.Fatalf("project = %q, want %q", gotProject, want)
	}
	if !check {
		t.Fatal("second-instance update request was lost before the project argument")
	}
}

func TestSecondInstanceRequestConsumesFlagShapedProjectValue(t *testing.T) {
	cwd := t.TempDir()
	project, check := secondInstanceRequest([]string{"--project", "--check-update"}, cwd)
	if want := filepath.Join(cwd, "--check-update"); project != want || check {
		t.Fatalf("request = (%q, %v), want (%q, false)", project, check, want)
	}
}

func TestSecondInstanceRequestMatchesStandardFlagSyntax(t *testing.T) {
	cwd := t.TempDir()
	project := filepath.Join(cwd, "project with spaces")

	gotProject, check := secondInstanceRequest([]string{"--project=" + project, "--check-update=true"}, cwd)
	if gotProject != project || !check {
		t.Fatalf("equals-form request = (%q, %v), want (%q, true)", gotProject, check, project)
	}

	gotProject, check = secondInstanceRequest([]string{"-project=" + project, "-check-update=false"}, cwd)
	if gotProject != project || check {
		t.Fatalf("single-dash false request = (%q, %v), want (%q, false)", gotProject, check, project)
	}
}

func TestSecondInstanceRequestHonoursFlagTerminatorAndPositionalStop(t *testing.T) {
	cwd := t.TempDir()
	for _, args := range [][]string{
		{"--", "--project", "later", "--check-update"},
		{"positional", "--project", "later", "--check-update"},
	} {
		project, check := secondInstanceRequest(args, cwd)
		if project != "" || check {
			t.Fatalf("request for %q = (%q, %v), want no flags after parse stop", args, project, check)
		}
	}
}

func TestSecondInstanceRequestMatchesFlagSetValueAndErrorRules(t *testing.T) {
	cwd := t.TempDir()
	project := filepath.Join(cwd, "folder")
	for _, test := range []struct {
		name      string
		args      []string
		wantPath  string
		wantCheck bool
	}{
		{name: "last empty project wins", args: []string{"--project=folder", "--project="}},
		{name: "last false bool wins", args: []string{"--check-update", "--check-update=false"}},
		{name: "last true bool wins", args: []string{"--check-update=false", "--check-update"}, wantCheck: true},
		{name: "bool does not consume following positional", args: []string{"--check-update", "false", "--project=folder"}, wantCheck: true},
		{name: "other string flag consumes flag-looking value", args: []string{"--node", "--check-update", "--project=folder"}, wantPath: project},
		{name: "string flag consumes terminator as value", args: []string{"--project", "--", "--check-update"}, wantPath: filepath.Join(cwd, "--"), wantCheck: true},
		{name: "parse error discards partial request", args: []string{"--project=folder", "--unknown"}},
		{name: "missing string value discards partial request", args: []string{"--check-update", "--project"}},
	} {
		t.Run(test.name, func(t *testing.T) {
			gotPath, gotCheck := secondInstanceRequest(test.args, cwd)
			if test.wantPath != "" && !filepath.IsAbs(test.wantPath) {
				test.wantPath = filepath.Join(cwd, test.wantPath)
			}
			if gotPath != test.wantPath || gotCheck != test.wantCheck {
				t.Fatalf("request for %q = (%q, %v), want (%q, %v)", test.args, gotPath, gotCheck, test.wantPath, test.wantCheck)
			}
		})
	}
}
