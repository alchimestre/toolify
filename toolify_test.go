package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"
	"testing"
)

const (
	directoryMode = 0o755
	fileMode      = 0o644

	skillFile = `---
name: demo
tools:
  - read
  - grep
---
Never edit the files you audit.
Return exactly one JSON object.
<critical>
NEVER push with --force.
</critical>
` + "```sh\n# must stay in the fence\n```\n" + `Never edit the files you audit.
`
	benchCopy = "Never edit the files you audit.\nReturn exactly one JSON object.\n"
)

func TestSurveyMergesCopiesAndFlagsContext(t *testing.T) {
	root := writeTree(t, map[string]string{
		"skills/demo/SKILL.md":     skillFile,
		"bench/arms/a.md":          benchCopy,
		"README.md":                "You must read this.\n",
		"app.py":                   "reply = client.messages.create(model=name)\n",
		".github/workflows/ci.yml": "on: push\n",
	})
	if err := os.Symlink(filepath.Join(root, "bench/arms/a.md"), filepath.Join(root, "bench/arms/link.md")); err != nil {
		t.Fatal(err)
	}
	at := func(refs ...string) []string {
		for index, ref := range refs {
			refs[index] = filepath.Join(root, ref)
		}
		return refs
	}
	want := []record{
		{Kind: kindToolList, Text: "tools: read, grep", At: at("skills/demo/SKILL.md:3")},
		{Kind: kindCandidate, ID: "c1", Text: "Never edit the files you audit.", Emphasis: 1,
			At: at("bench/arms/a.md:1", "bench/arms/link.md:1", "skills/demo/SKILL.md:7", "skills/demo/SKILL.md:15")},
		{Kind: kindCandidate, ID: "c2", Text: "Return exactly one JSON object.",
			At: at("bench/arms/a.md:2", "bench/arms/link.md:2", "skills/demo/SKILL.md:8")},
		{Kind: kindCandidate, ID: "c3", Text: "NEVER push with --force.", Emphasis: 2, At: at("skills/demo/SKILL.md:10")},
		{Kind: kindCandidate, ID: "c4", Text: "# must stay in the fence", InFence: true, At: at("skills/demo/SKILL.md:13")},
		{Kind: kindLLMCall, Text: "reply = client.messages.create(model=name)", At: at("app.py:1")},
		{Kind: kindEnforcement, At: at(".github/workflows")},
	}

	var output bytes.Buffer
	if err := survey([]string{root}, &output); err != nil {
		t.Fatal(err)
	}
	var got []record
	decoder := json.NewDecoder(&output)
	for decoder.More() {
		var line record
		if err := decoder.Decode(&line); err != nil {
			t.Fatal(err)
		}
		got = append(got, line)
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("survey records:\n got %+v\nwant %+v", got, want)
	}
}

func TestReportRanksCountsAndSeparatesUnverified(t *testing.T) {
	survey := []record{
		{Kind: kindCandidate, ID: "c1", Text: "NEVER push with --force.", At: []string{"a.md:1"}, Emphasis: 1},
		{Kind: kindCandidate, ID: "c2", Text: "Return exactly one JSON object.", At: []string{"a.md:2"}},
		{Kind: kindCandidate, ID: "c3", Text: "Never be rude.", At: []string{"a.md:3"}},
		{Kind: kindCandidate, ID: "c4", Text: "# must stay in the fence", At: []string{"a.md:5"}, InFence: true},
		{Kind: kindCandidate, ID: "c5", Text: "Never edits.", At: []string{"a.md:6"}},
		{Kind: kindCandidate, ID: "c6", Text: "At most 60 words.", At: []string{"a.md:7"}},
		{Kind: kindToolList, Text: "tools: read", At: []string{"a.md:9"}},
	}
	verdicts := `
{"id":"c2","verdict":"pass","form":"output_validator","change":"schema"}
{"id":"c6","verdict":"pass","form":"output_validator","change":"schema"}
{"id":"c1","verdict":"pass","form":"deny_rule","change":"hook"}
{"id":"c3","verdict":"prose"}
{"id":"c5","verdict":"hard","enforced_by":"tools: line in a.md"}
{"id":"x1","at":"app.py:9","text":"Answer yes or no","verdict":"pass","form":"answer_enum","change":"enum"}
{"change":"schema","build":"Validate the final output","lives_in":"cli.py report","damage":"reversible","prose_after":"a.md:2 goes"}
{"change":"hook","build":"Deny rule on push --force","lives_in":".claude/settings.json permissions.deny","damage":"irreversible","bypass_left":"a script that pushes"}
{"change":"enum","build":"Enum in the answer schema","looked_for":"structured output in the provider docs","damage":"reversible"}
`
	page, err := runReportOn(t, survey, verdicts)
	if err != nil {
		t.Fatal(err)
	}
	changes := between(t, page, "## Changes", "## Unverified mechanism")
	unverified := between(t, page, "## Unverified mechanism", "## Already hard")
	alreadyHard := between(t, page, "## Already hard", "## Counts")
	for section, wanted := range map[string]string{
		changes: "1. **Deny rule on push --force**\n",
		unverified: "1. **Enum in the answer schema**\n   - Looked for: structured output in the provider docs\n" +
			"   - Holds:\n     - `app.py:9` \"Answer yes or no\"\n",
		alreadyHard: "- `a.md:6` \"Never edits.\"\n  - Enforced by: tools: line in a.md\n",
		page:        "| 7 | 1 | 1 | 1 | 4 |",
	} {
		if !strings.Contains(section, wanted) {
			t.Errorf("missing %q in:\n%s", wanted, section)
		}
	}
	secondChange := "2. **Validate the final output**\n   - Lives in: cli.py report\n   - Holds:\n" +
		"     - `a.md:2` \"Return exactly one JSON object.\"\n     - `a.md:7` \"At most 60 words.\"\n" +
		"   - Prose after: a.md:2 goes\n"
	if !strings.Contains(changes, secondChange) {
		t.Errorf("missing %q in:\n%s", secondChange, changes)
	}
	if strings.Contains(changes, "Enum in the answer schema") {
		t.Errorf("unverified change listed under Changes:\n%s", changes)
	}
}

func TestReportRejectsVerdictsThatDoNotAddUp(t *testing.T) {
	survey := []record{
		{Kind: kindCandidate, ID: "c1", Text: "Never push.", At: []string{"a.md:1"}},
		{Kind: kindCandidate, ID: "c2", Text: "Always test.", At: []string{"a.md:2"}},
	}
	verdicts := `
{"id":"c1","verdict":"pass","form":"nope","change":"ghost"}
{"id":"c9","verdict":"prose"}
{"change":"idle","build":"A hook","lives_in":"settings","damage":"huge"}
`
	_, err := runReportOn(t, survey, verdicts)
	if err == nil {
		t.Fatal("report accepted verdicts that do not add up")
	}
	for _, problem := range []string{
		`c1: form "nope"`,
		`c1: change "ghost" is not defined`,
		"c2: no verdict (a.md:2)",
		"c9: not in the survey",
		`change idle: damage "huge"`,
		"change idle: no pass verdict names it",
	} {
		if !strings.Contains(err.Error(), problem) {
			t.Errorf("missing problem %q in:\n%v", problem, err)
		}
	}
}

func TestSkillListsTheFormsInRankOrder(t *testing.T) {
	skill, err := os.ReadFile("skills/toolify/SKILL.md")
	if err != nil {
		t.Fatal(err)
	}
	tables := between(t, string(skill), "# Hard forms", "# Report")
	var listed []string
	for _, row := range regexp.MustCompile("(?m)^\\| `([a-z_]+)` \\|").FindAllStringSubmatch(tables, allMatches) {
		listed = append(listed, row[1])
	}
	if !reflect.DeepEqual(listed, forms) {
		t.Errorf("SKILL.md forms:\n got %v\nwant %v", listed, forms)
	}
}

func writeTree(t *testing.T, files map[string]string) string {
	t.Helper()
	root := t.TempDir()
	for name, content := range files {
		path := filepath.Join(root, name)
		if err := os.MkdirAll(filepath.Dir(path), directoryMode); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), fileMode); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

func runReportOn(t *testing.T, survey []record, verdicts string) (string, error) {
	t.Helper()
	var surveyLines bytes.Buffer
	if err := writeRecords(&surveyLines, survey); err != nil {
		t.Fatal(err)
	}
	root := writeTree(t, map[string]string{
		"survey.jsonl":   surveyLines.String(),
		"verdicts.jsonl": verdicts,
	})
	var page bytes.Buffer
	err := report(filepath.Join(root, "survey.jsonl"), filepath.Join(root, "verdicts.jsonl"), &page)
	return page.String(), err
}

func between(t *testing.T, text, start, end string) string {
	t.Helper()
	_, rest, foundStart := strings.Cut(text, start)
	section, _, foundEnd := strings.Cut(rest, end)
	if !foundStart || !foundEnd {
		t.Fatalf("no section between %q and %q in:\n%s", start, end, text)
	}
	return section
}
