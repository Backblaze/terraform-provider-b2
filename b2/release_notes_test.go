//####################################################################
//
// File: b2/release_notes_test.go
//
// Copyright 2026 Backblaze Inc. All Rights Reserved.
//
// License https://www.backblaze.com/using_b2_code.html
//
//####################################################################

package b2

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// requireTool skips when a tool the release scripts need is missing, except in CI, where it must exist.
func requireTool(t *testing.T, name string) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("the release scripts run on Linux runners")
	}
	if _, err := exec.LookPath(name); err != nil {
		if os.Getenv("CI") != "" {
			t.Fatalf("%s is required in CI: %v", name, err)
		}
		t.Skipf("%s is not installed", name)
	}
}

func cdStepRun(t *testing.T, job, name string) string {
	t.Helper()
	jobs := workflowMap(t, readWorkflow(t, "cd.yml")["jobs"], "release jobs")
	steps, _ := workflowMap(t, jobs[job], job)["steps"].([]interface{})
	for _, rawStep := range steps {
		step := workflowMap(t, rawStep, "release step")
		if step["name"] == name {
			run, _ := step["run"].(string)
			return run
		}
	}
	t.Fatalf("step %q is missing from job %s", name, job)
	return ""
}

// runReleaseNotesStep runs the "Read the Changelog" step of cd.yml as the runner does, in dir, and returns
// the notes file it wrote.
func runReleaseNotesStep(t *testing.T, dir, version string) (string, string, error) {
	t.Helper()
	requireTool(t, "bash")
	requireTool(t, "awk")
	tmp := t.TempDir()
	output := filepath.Join(tmp, "github-output")
	cmd := exec.Command("bash", "-eo", "pipefail", "-c", cdStepRun(t, "build-and-deploy", "Read the Changelog"))
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "RUNNER_TEMP="+tmp, "GITHUB_OUTPUT="+output, "VERSION="+version)
	var stderr strings.Builder
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return "", stderr.String(), err
	}
	notesFile := filepath.Join(tmp, "release-notes.md")
	if raw, err := os.ReadFile(output); err != nil || string(raw) != "changes_file="+notesFile+"\n" {
		t.Fatalf("step output = %q (%v), want changes_file=%s", raw, err, notesFile)
	}
	notes, err := os.ReadFile(notesFile)
	if err != nil {
		t.Fatal(err)
	}
	return string(notes), stderr.String(), nil
}

// The release body must stay the text the previous release action published for these versions.
func TestReleaseNotesMatchPublishedReleases(t *testing.T) {
	published, err := filepath.Glob(filepath.Join("..", "scripts", "testdata", "release-notes", "published", "v*.md"))
	if err != nil || len(published) == 0 {
		t.Fatalf("no published release bodies found: %v", err)
	}
	for _, path := range published {
		version := strings.TrimSuffix(strings.TrimPrefix(filepath.Base(path), "v"), ".md")
		t.Run(version, func(t *testing.T) {
			want, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			notes, stderr, err := runReleaseNotesStep(t, "..", version)
			if err != nil {
				t.Fatalf("step failed: %v\n%s", err, stderr)
			}
			// The files hold `gh release view --json body --jq .body`, which adds a final newline.
			if notes+"\n" != string(want) {
				t.Errorf("notes for %s differ from the published body\ngot:\n%q\nwant:\n%q", version, notes, want)
			}
		})
	}
}

func TestReleaseNotesFixture(t *testing.T) {
	dir := t.TempDir()
	for src, dst := range map[string]string{
		filepath.Join("..", "scripts", "testdata", "release-notes", "CHANGELOG.md"): "CHANGELOG.md",
		filepath.Join("..", "scripts", "release-notes.awk"):                         filepath.Join("scripts", "release-notes.awk"),
	} {
		raw, err := os.ReadFile(src)
		if err != nil {
			t.Fatal(err)
		}
		if dst == "CHANGELOG.md" {
			// A final definition that ends in spaces, kept out of the fixture file because editors strip them.
			raw = append(raw, "[notes]: https://example.com/notes  \n"...)
		}
		if err := os.MkdirAll(filepath.Dir(filepath.Join(dir, dst)), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, dst), raw, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	// Expected values come from mindsers/changelog-reader-action v2.4.0 (1faaf50) run on the same fixture.
	cases := []struct {
		version, want, wantErr string
	}{
		{
			version: "1.2.0",
			// The entry's own definition line is dropped; the tab-separated [guide] definition is appended once,
			// and the final [notes] definition without its trailing spaces.
			want: "\n### Added\n\n* See the [Guide][] and the [guide][] again.\n* A [missing][] reference has no definition.\n" +
				"* An [inline](https://example.com/inline) link is kept.\n* The [notes][] definition is the last line of the file.\n" +
				"\n[guide]:\thttps://example.com/guide\n[notes]: https://example.com/notes",
		},
		{version: "1.0.0", want: "\n### Fixed\n\n* First release.\n"},
		{version: "1.1.0", wantErr: "Log entry for version 1.1.0 is empty"},
		{version: "9.9.9", wantErr: "No log entry found for version 9.9.9"},
		{version: "1.2", wantErr: "No log entry found for version 1.2"},
	}
	for _, tc := range cases {
		t.Run(tc.version, func(t *testing.T) {
			notes, stderr, err := runReleaseNotesStep(t, dir, tc.version)
			if tc.wantErr != "" {
				if err == nil || !strings.Contains(stderr, tc.wantErr) {
					t.Fatalf("err = %v, stderr = %q, want failure with %q", err, stderr, tc.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("step failed: %v\n%s", err, stderr)
			}
			if notes != tc.want {
				t.Errorf("notes = %q, want %q", notes, tc.want)
			}
		})
	}
}
