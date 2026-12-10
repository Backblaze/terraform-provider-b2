//####################################################################
//
// File: b2/changelog_check_test.go
//
// Copyright 2026 Backblaze Inc. All Rights Reserved.
//
// License https://www.backblaze.com/using_b2_code.html
//
//####################################################################

package b2

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
)

func runNode(t *testing.T, dir, script, stdin string, args ...string) string {
	t.Helper()
	requireTool(t, "node")
	module, err := filepath.Abs(filepath.Join("..", "scripts", "changelog-check.cjs"))
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("node", append([]string{"-e", script, module}, args...)...)
	cmd.Dir = dir
	cmd.Stdin = strings.NewReader(stdin)
	var stderr strings.Builder
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("node failed: %v\n%s", err, stderr.String())
	}
	return string(out)
}

const validateChangelogDriver = `
const { validateChangelog } = require(process.argv[1]);
let result;
try {
  const { version, isUnreleased } = validateChangelog(require('node:fs').readFileSync(0, 'utf8'));
  result = { version, isUnreleased };
} catch (error) {
  result = { error: error.message };
}
process.stdout.write(JSON.stringify(result));
`

type changelogResult struct {
	Version      string `json:"version"`
	IsUnreleased bool   `json:"isUnreleased"`
	Error        string `json:"error"`
}

func TestValidateChangelog(t *testing.T) {
	base := []string{
		"# Changelog", "", "## [Unreleased]", "", "### Fixed", "* Fix a.", "",
		"## [1.1.0] - 2024-02-03", "", "### Added", "* Add b.", "",
		"## [1.0.0] - 2024-01-02", "", "### Changed", "* Change c.", "",
	}
	edit := func(f func([]string) []string) string { return strings.Join(f(slices.Clone(base)), "\n") }
	set := func(i int, line string) string {
		return edit(func(l []string) []string { l[i] = line; return l })
	}
	current, err := os.ReadFile(filepath.Join("..", "CHANGELOG.md"))
	if err != nil {
		t.Fatal(err)
	}
	// Expected messages are what zattoo/changelog 2.0.0 (0525217) src/validate.js returns for the same text.
	cases := []struct {
		name, text string
		want       changelogResult
	}{
		{"CHANGELOG.md", string(current), changelogResult{Version: "Unreleased", IsUnreleased: true}},
		{"valid", strings.Join(base, "\n"), changelogResult{Version: "Unreleased", IsUnreleased: true}},
		{"released latest", edit(func(l []string) []string { return slices.Delete(l, 2, 7) }), changelogResult{Version: "1.1.0"}},
		{"title spaces", set(0, "#  Changelog"), changelogResult{Error: "\nTitle has incorrect spaces\n └─ Line: 1, #  Changelog"}},
		{"title not first", edit(func(l []string) []string { return slices.Insert(l, 0, "") }),
			changelogResult{Error: "\nTitle should be the fist line of the document\n └─ Line: 2, # Changelog"}},
		{"no title", edit(func(l []string) []string { return slices.Delete(l, 0, 1) }), changelogResult{Error: "\nNo title is present"}},
		{"two titles", edit(func(l []string) []string { return slices.Insert(l, 1, "", "# Other") }),
			changelogResult{Error: "\nTitle should be the fist line of the document\n └─ Line: 3, # Other\n\nOnly one title is allowed\n ├─ Line: 1, # Changelog\n └─ Line: 3, # Other"}},
		{"dash separation", set(7, "## [1.1.0] 2024-02-03"),
			changelogResult{Error: "\nUse a valid dash separation \" - \" between the version and date\n └─ Line: 8, ## [1.1.0] 2024-02-03"}},
		{"missing date", set(7, "## [1.1.0]"),
			changelogResult{Error: "\nUse a valid dash separation \" - \" between the version and date\n └─ Line: 8, ## [1.1.0]\n\nA valid date is required for a version\n └─ Line: 8, ## [1.1.0]\n\nIs not a valid version\n └─ Line: 8, ## [1.1.0]"}},
		{"invalid date", set(7, "## [1.1.0] - 2024-13-45"),
			changelogResult{Error: "\nDate \"2024-13-45\" is not valid\n └─ Line: 8, ## [1.1.0] - 2024-13-45"}},
		{"version spaces", set(7, "##  [1.1.0] - 2024-02-03"),
			changelogResult{Error: "\nA valid date is required for a version\n └─ Line: 8, ##  [1.1.0] - 2024-02-03\n\nHas incorrect spaces\n └─ Line: 8, ##  [1.1.0] - 2024-02-03\n\nIs not a valid version\n └─ Line: 8, ##  [1.1.0] - 2024-02-03"}},
		{"invalid version", set(7, "## [1.1] - 2024-02-03"),
			changelogResult{Error: "\nA valid date is required for a version\n └─ Line: 8, ## [1.1] - 2024-02-03\n\nIs not a valid version\n └─ Line: 8, ## [1.1] - 2024-02-03"}},
		{"no blank before version", edit(func(l []string) []string { return slices.Delete(l, 6, 7) }),
			changelogResult{Error: "\nA version heading needs an empty line before\n └─ Line: 7, ## [1.1.0] - 2024-02-03"}},
		{"no blank after version", edit(func(l []string) []string { return slices.Delete(l, 8, 9) }),
			changelogResult{Error: "\nA version heading needs an empty line after\n └─ Line: 8, ## [1.1.0] - 2024-02-03\n\nA type heading needs an empty line before\n └─ Line: 9, ### Added"}},
		{"invalid type", set(9, "### Misc"),
			changelogResult{Error: "\nIs not a valid type of (Added|Changed|Deprecated|Removed|Fixed|Security|Infrastructure|Updated)\n └─ Line: 10, ### Misc"}},
		{"type spaces", set(9, "###  Added"), changelogResult{Error: "\nType has incorrect spaces\n └─ Line: 10, ###  Added"}},
		{"no blank before type", edit(func(l []string) []string { return slices.Insert(l, 9, "* Note.") }),
			changelogResult{Error: "\nA type heading needs an empty line before\n └─ Line: 11, ### Added"}},
		{"blank after type", edit(func(l []string) []string { return slices.Insert(l, 10, "") }),
			changelogResult{Error: "\nA type heading can't have an empty line after\n └─ Line: 10, ### Added"}},
		{"two unreleased", edit(func(l []string) []string { return slices.Insert(l, 7, "## [Unreleased]", "") }),
			changelogResult{Error: "\nOnly one unreleased version is permitted\n ├─ Line: 3, ## [Unreleased]\n └─ Line: 8, ## [Unreleased]\n\nVersion repeated on lines\n ├─ Line: 3, ## [Unreleased]\n └─ Line: 8, ## [Unreleased]"}},
		{"unreleased not first", edit(func(l []string) []string {
			unreleased := slices.Clone(l[2:7])
			return slices.Insert(slices.Delete(l, 2, 7), 9, unreleased...)
		}), changelogResult{Error: "\nUnreleased version must be the fist version heading\n └─ Line: 10, ## [Unreleased]"}},
		{"repeated version", set(12, "## [1.1.0] - 2024-01-02"),
			changelogResult{Error: "\nVersion repeated on lines\n ├─ Line: 8, ## [1.1.0] - 2024-02-03\n └─ Line: 13, ## [1.1.0] - 2024-01-02"}},
		{"version order", edit(func(l []string) []string {
			l[7], l[12] = "## [1.0.0] - 2024-02-03", "## [1.1.0] - 2024-01-02"
			return l
		}), changelogResult{Error: "\nPrevious version can't be smaller than the next one\n ├─ Line: 8, ## [1.0.0] - 2024-02-03\n └─ Line: 13, ## [1.1.0] - 2024-01-02"}},
		{"repeated type", edit(func(l []string) []string { return slices.Insert(l, 11, "", "### Added", "* Add d.") }),
			changelogResult{Error: "\nVersion \"1.1.0\" can't have repeated headings\n └─ Line: 8, ## [1.1.0] - 2024-02-03"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var got changelogResult
			out := runNode(t, ".", validateChangelogDriver, tc.text)
			if err := json.Unmarshal([]byte(out), &got); err != nil {
				t.Fatalf("bad driver output %q: %v", out, err)
			}
			if got != tc.want {
				t.Errorf("validateChangelog = %+v, want %+v", got, tc.want)
			}
		})
	}
}

const changelogCheckDriver = `
const check = require(process.argv[1]);
const { labels, files, head } = JSON.parse(require('node:fs').readFileSync(0, 'utf8'));
const calls = { info: [], failed: [] };
const core = { info: (m) => calls.info.push(m), debug() {}, setFailed: (m) => calls.failed.push(m) };
const github = {
  rest: { pulls: { listFiles: 'listFiles' } },
  paginate: async (method, params) => {
    if (method !== 'listFiles' || params.owner !== 'o' || params.repo !== 'r' || params.pull_number !== 7 || params.per_page !== 100) {
      throw new Error('unexpected request ' + JSON.stringify(params));
    }
    return files.map((filename) => ({ filename }));
  },
};
const context = {
  repo: { owner: 'o', repo: 'r' },
  payload: { pull_request: { number: 7, labels: labels.map((name) => ({ name })), head: { ref: head }, base: { ref: 'master' } } },
};
check({ github, context, core }).then(() => process.stdout.write(JSON.stringify(calls)));
`

func TestChangelogCheckPullRequest(t *testing.T) {
	many := make([]string, 0, 150)
	for i := range 149 {
		many = append(many, fmt.Sprintf("b2/file%d.go", i))
	}
	many = append(many, "CHANGELOG.md")
	broken := t.TempDir()
	if err := os.WriteFile(filepath.Join(broken, "CHANGELOG.md"), []byte("# Changelog\n\n## [Unreleased]\n\n### Misc\n* x.\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	type calls struct {
		Info   []string `json:"info"`
		Failed []string `json:"failed"`
	}
	missing := `Files in "root" have been modified but "CHANGELOG.md" was not modified`
	cases := []struct {
		name, dir, head string
		labels, files   []string
		want            calls
	}{
		{"skip label", "..", "feature", []string{"bug", "-changelog"}, []string{"b2/provider.go"},
			calls{Info: []string{"Ignore the action due to label -changelog"}, Failed: []string{}}},
		{"no changelog change", "..", "feature", []string{}, []string{"b2/provider.go"}, calls{Info: []string{}, Failed: []string{missing}}},
		{"changelog after file 100", "..", "feature", []string{}, many, calls{Info: []string{}, Failed: []string{}}},
		{"release branch", "..", "release/0.15", []string{}, []string{"CHANGELOG.md"}, calls{Info: []string{}, Failed: []string{}}},
		{"invalid changelog", broken, "feature", []string{}, []string{"CHANGELOG.md"},
			calls{Info: []string{}, Failed: []string{"\nIs not a valid type of (Added|Changed|Deprecated|Removed|Fixed|Security|Infrastructure|Updated)\n └─ Line: 5, ### Misc"}}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			input, err := json.Marshal(map[string]interface{}{"labels": tc.labels, "files": tc.files, "head": tc.head})
			if err != nil {
				t.Fatal(err)
			}
			var got calls
			out := runNode(t, tc.dir, changelogCheckDriver, string(input))
			if err := json.Unmarshal([]byte(out), &got); err != nil {
				t.Fatalf("bad driver output %q: %v", out, err)
			}
			if !reflect.DeepEqual(got, tc.want) {
				t.Errorf("check = %+v, want %+v", got, tc.want)
			}
		})
	}
}
