package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"
)

const (
	directoryMode = 0o755
	fileMode      = 0o644

	skillPath     = "../../skills/toolify/SKILL.md"
	corpusProject = "../../testdata/corpus/project"
	corpusLabels  = "../../testdata/corpus/labels.jsonl"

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
	benchCopy   = "Never edit the files you audit.\nReturn exactly one JSON object.\n"
	codeFile    = "reply = client.messages.create(model=name)\nTOOL = {\"description\": \"Refund. reason must be one of late or lost.\"}\n"
	ledgerLines = `{"text":"Return exactly one JSON object.","verdict":"prose"}
{"text":"Never edit the files you audit.","verdict":"pass","form":"tool_list"}
{"text":"Never guess the label.","verdict":"hard","enforced_by":"the caller","enforcer_file":"app.py"}
`

	rankedVerdicts = `
{"id":"c2","verdict":"pass","form":"output_validator","change":"schema"}
{"id":"c6","verdict":"pass","form":"output_validator","change":"schema"}
{"id":"c1","verdict":"pass","form":"deny_rule","change":"hook"}
{"id":"c3","verdict":"prose"}
{"id":"c5","verdict":"hard","enforced_by":"tools: line","enforcer_file":"ROOT/agent.md","enforcer_text":"tools: read"}
{"id":"x1","at":"app.py:9","text":"Answer yes or no","verdict":"pass","form":"answer_enum","change":"enum"}
{"change":"schema","build":"Validate the final output","lives_in":"cli.py report","proof":"cli.py report < bad.json","damage":"reversible","prose_after":"a.md:2 goes"}
{"change":"hook","build":"Deny rule on push --force","lives_in":".claude/settings.json permissions.deny","proof":"hook < force-push.json","damage":"irreversible","bypass_left":"a script that pushes"}
{"change":"enum","build":"Enum in the answer schema","looked_for":"structured output in the provider docs","damage":"reversible"}
`
)

var rankedSurvey = []record{
	{Kind: kindCandidate, ID: "c1", Text: "NEVER push with --force.", At: []string{"a.md:1"}, Emphasis: 1},
	{Kind: kindCandidate, ID: "c2", Text: "Return exactly one JSON object.", At: []string{"a.md:2"}},
	{Kind: kindCandidate, ID: "c3", Text: "Never be rude.", At: []string{"a.md:3"}},
	{Kind: kindCandidate, ID: "c4", Text: "# must stay in the fence", At: []string{"a.md:5"}, InFence: true},
	{Kind: kindCandidate, ID: "c5", Text: "Never edits.", At: []string{"a.md:6"}},
	{Kind: kindCandidate, ID: "c6", Text: "At most 60 words.", At: []string{"a.md:7"}},
	{Kind: kindCandidate, ID: "c7", Text: "Keep answers short.", At: []string{"a.md:8"}, LedgerVerdict: verdictProse},
	{Kind: kindToolList, Text: "tools: read", At: []string{"a.md:9"}},
}

func TestSurveyMergesSourcesAndFlagsContext(t *testing.T) {
	root := writeTree(t, map[string]string{
		"skills/demo/SKILL.md":     skillFile,
		"bench/arms/a.md":          benchCopy,
		"README.md":                "You must read this.\n",
		"app.py":                   codeFile,
		"prompts/triage.txt":       "Never guess the label.\n",
		"rules/style.md":           "- Use pnpm for installs.\n- name: not an instruction\n",
		".github/workflows/ci.yml": "on: push\n",
		ledgerName:                 ledgerLines,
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
		{Kind: kindCandidate, ID: "c1", Text: `TOOL = {"description": "Refund. reason must be one of late or lost."}`, At: at("app.py:2")},
		{Kind: kindCandidate, ID: "c2", Text: "Never edit the files you audit.", Emphasis: 1,
			At: at("bench/arms/a.md:1", "bench/arms/link.md:1", "skills/demo/SKILL.md:7", "skills/demo/SKILL.md:15")},
		{Kind: kindCandidate, ID: "c3", Text: "Return exactly one JSON object.", LedgerVerdict: verdictProse,
			At: at("bench/arms/a.md:2", "bench/arms/link.md:2", "skills/demo/SKILL.md:8")},
		{Kind: kindCandidate, ID: "c4", Text: "Never guess the label.", At: at("prompts/triage.txt:1"),
			LedgerVerdict: verdictHard, EnforcedBy: "the caller", EnforcerFile: filepath.Join(root, "app.py")},
		{Kind: kindCandidate, ID: "c5", Text: "- Use pnpm for installs.", At: at("rules/style.md:1")},
		{Kind: kindCandidate, ID: "c6", Text: "NEVER push with --force.", Emphasis: 2, At: at("skills/demo/SKILL.md:10")},
		{Kind: kindCandidate, ID: "c7", Text: "# must stay in the fence", InFence: true, At: at("skills/demo/SKILL.md:13")},
		{Kind: kindLLMCall, Text: "reply = client.messages.create(model=name)", At: at("app.py:1")},
		{Kind: kindEnforcement, At: at(".github/workflows")},
	}

	got := surveyRecords(t, root)
	if !reflect.DeepEqual(got, want) {
		t.Errorf("survey records:\n got %+v\nwant %+v", got, want)
	}
}

func TestReportRanksCountsAndSeparatesUnverified(t *testing.T) {
	surveyPath, verdictsPath, _ := auditFiles(t, rankedSurvey, rankedVerdicts)
	var output bytes.Buffer
	if err := report(surveyPath, verdictsPath, "", &output); err != nil {
		t.Fatal(err)
	}
	page := output.String()
	changes := between(t, page, "## Changes", "## Unverified mechanism")
	unverified := between(t, page, "## Unverified mechanism", "## Already hard")
	alreadyHard := between(t, page, "## Already hard", "## Counts")
	for section, wanted := range map[string]string{
		changes: "1. **Deny rule on push --force**\n",
		unverified: "1. **Enum in the answer schema**\n   - Looked for: structured output in the provider docs\n" +
			"   - Holds:\n     - `app.py:9` \"Answer yes or no\"\n",
		alreadyHard: "- `a.md:6` \"Never edits.\"\n  - Enforced by: tools: line\n",
		page:        "| 8 | 1 | 2 | 1 | 4 |",
	} {
		if !strings.Contains(section, wanted) {
			t.Errorf("missing %q in:\n%s", wanted, section)
		}
	}
	secondChange := "2. **Validate the final output**\n   - Lives in: cli.py report\n   - Holds:\n" +
		"     - `a.md:2` \"Return exactly one JSON object.\"\n     - `a.md:7` \"At most 60 words.\"\n" +
		"   - Proof: cli.py report < bad.json\n   - Prose after: a.md:2 goes\n"
	if !strings.Contains(changes, secondChange) {
		t.Errorf("missing %q in:\n%s", secondChange, changes)
	}
	if strings.Contains(changes, "Enum in the answer schema") {
		t.Errorf("unverified change listed under Changes:\n%s", changes)
	}
}

func TestReportRejectsVerdictsThatDoNotAddUp(t *testing.T) {
	surveyed := []record{
		{Kind: kindCandidate, ID: "c1", Text: "Never push.", At: []string{"a.md:1"}},
		{Kind: kindCandidate, ID: "c2", Text: "Always test.", At: []string{"a.md:2"}},
		{Kind: kindCandidate, ID: "c3", Text: "Never edits.", At: []string{"a.md:3"}},
	}
	verdicts := `
{"id":"c1","verdict":"pass","form":"nope","change":"ghost"}
{"id":"c9","verdict":"prose"}
{"id":"c3","verdict":"hard","enforced_by":"a hook","enforcer_file":"ROOT/gone.sh"}
{"change":"idle","build":"A hook","lives_in":"settings","damage":"huge"}
`
	surveyPath, verdictsPath, root := auditFiles(t, surveyed, verdicts)
	err := report(surveyPath, verdictsPath, "", &bytes.Buffer{})
	if err == nil {
		t.Fatal("report accepted verdicts that do not add up")
	}
	for _, problem := range []string{
		`c1: form "nope"`,
		`c1: change "ghost" is not defined`,
		"c2: no verdict (a.md:2)",
		"c3: enforcer_file " + root + "/gone.sh does not exist",
		"c9: not in the survey",
		`change idle: damage "huge"`,
		"change idle: proof is empty",
		"change idle: no pass verdict names it",
	} {
		if !strings.Contains(err.Error(), problem) {
			t.Errorf("missing problem %q in:\n%v", problem, err)
		}
	}
}

func TestAddedCandidateTakesAtAsOneStringOrAList(t *testing.T) {
	for _, at := range []string{`"app.py:9"`, `["app.py:9", "app.py:14"]`} {
		verdicts := `{"id":"x1","at":` + at + `,"text":"Answer yes or no","verdict":"prose"}`
		surveyPath, verdictsPath, _ := auditFiles(t, nil, verdicts)
		var page bytes.Buffer
		if err := report(surveyPath, verdictsPath, "", &page); err != nil {
			t.Errorf("at %s: %v", at, err)
		}
		if !strings.Contains(page.String(), "| 1 | 0 | 1 | 0 | 0 |") {
			t.Errorf("at %s: added candidate not counted as prose in:\n%s", at, page.String())
		}
	}
}

func TestRecordedBreaksOutrankTheNumberOfConstraints(t *testing.T) {
	surveyed := []record{
		{Kind: kindCandidate, ID: "c1", Text: "Never push.", At: []string{"a.md:1"}},
		{Kind: kindCandidate, ID: "c2", Text: "Never rebase.", At: []string{"a.md:2"}},
		{Kind: kindCandidate, ID: "c3", Text: "Use pnpm.", At: []string{"./sub/b.md:4"}},
	}
	verdicts := `
{"id":"c1","verdict":"pass","form":"deny_rule","change":"wide"}
{"id":"c2","verdict":"pass","form":"deny_rule","change":"wide"}
{"id":"c3","verdict":"pass","form":"deny_rule","change":"narrow"}
{"change":"wide","build":"Wide change","lives_in":"settings","proof":"hook < push.json","damage":"reversible"}
{"change":"narrow","build":"Narrow change","lives_in":"settings","proof":"hook < npm.json","damage":"reversible"}
`
	surveyPath, verdictsPath, root := auditFiles(t, surveyed, verdicts)
	breaksPath := filepath.Join(root, "counts.json")
	counts := `{"window": "30d", "rules": [{"id": "use-pnpm", "source": "sub/b.md:4", "violations": 7}]}`
	if err := os.WriteFile(breaksPath, []byte(counts), fileMode); err != nil {
		t.Fatal(err)
	}
	for breaks, first := range map[string]string{
		"":         "1. **Wide change**",
		breaksPath: "1. **Narrow change**\n   - Lives in: settings\n   - Holds:\n     - `./sub/b.md:4` \"Use pnpm.\"\n   - Breaks recorded: 7\n",
	} {
		var page bytes.Buffer
		if err := report(surveyPath, verdictsPath, breaks, &page); err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(page.String(), first) {
			t.Errorf("breaks file %q: missing %q in:\n%s", breaks, first, page.String())
		}
	}
}

func TestLedgerKeepsSurveyedVerdictsAndCheckFindsAMissingEnforcer(t *testing.T) {
	surveyPath, verdictsPath, root := auditFiles(t, rankedSurvey, rankedVerdicts)
	var output bytes.Buffer
	if err := ledger(surveyPath, verdictsPath, root, &output); err != nil {
		t.Fatal(err)
	}
	ledgerPath := filepath.Join(root, ledgerName)
	if err := os.WriteFile(ledgerPath, output.Bytes(), fileMode); err != nil {
		t.Fatal(err)
	}
	lines, err := readJSONLines[entry](ledgerPath)
	if err != nil {
		t.Fatal(err)
	}
	enforcer := filepath.Join(root, "agent.md")
	hard := entry{Text: "Never edits.", Verdict: verdictHard, EnforcedBy: "tools: line", EnforcerFile: "agent.md", EnforcerText: "tools: read"}
	surveyedCandidates := len(rankedSurvey) - 1
	isHardLine := func(line entry) bool { return reflect.DeepEqual(line, hard) }
	if len(lines) != surveyedCandidates || !slices.ContainsFunc(lines, isHardLine) {
		t.Errorf("ledger lines:\n got %+v\nwant %d lines, one of them %+v", lines, surveyedCandidates, hard)
	}

	if err := check(ledgerPath, &bytes.Buffer{}); err != nil {
		t.Errorf("check with the enforcer present: %v", err)
	}
	if err := os.Remove(enforcer); err != nil {
		t.Fatal(err)
	}
	err = check(ledgerPath, &bytes.Buffer{})
	if err == nil || !strings.Contains(err.Error(), `"Never edits.": enforcer_file `+enforcer+" does not exist") {
		t.Errorf("check with the enforcer removed: %v", err)
	}
}

func TestScoreCountsVerdictAndFormAgreement(t *testing.T) {
	surveyPath, verdictsPath, root := auditFiles(t, rankedSurvey, rankedVerdicts)
	referencePath := filepath.Join(root, "labels.jsonl")
	reference := `
{"text":"NEVER push with --force.","verdict":"pass","form":"deny_rule"}
{"text":"Return exactly one JSON object.","verdict":"pass","form":"structured_output"}
{"text":"Never be rude.","verdict":"pass","form":"content_check"}
{"text":"Never edits.","verdict":"hard"}
`
	if err := os.WriteFile(referencePath, []byte(reference), fileMode); err != nil {
		t.Fatal(err)
	}
	var output bytes.Buffer
	if err := score(surveyPath, verdictsPath, referencePath, &output); err != nil {
		t.Fatal(err)
	}
	want := "Verdicts agree: 3 of 4 (75%)\nForms agree: 1 of 2 shared passes (50%)\n" +
		"- `a.md:2` \"Return exactly one JSON object.\": expected form structured_output, got output_validator\n" +
		"- `a.md:3` \"Never be rude.\": expected pass, got prose\n"
	if output.String() != want {
		t.Errorf("score:\n got %q\nwant %q", output.String(), want)
	}
}

func TestCorpusLabelsMatchItsSurvey(t *testing.T) {
	labels, err := readJSONLines[entry](corpusLabels)
	if err != nil {
		t.Fatal(err)
	}
	labelled := map[string]bool{}
	for _, label := range labels {
		labelled[label.Text] = true
	}
	surveyed := map[string]bool{}
	for _, line := range surveyRecords(t, corpusProject) {
		if line.Kind != kindCandidate {
			continue
		}
		surveyed[line.Text] = true
		if !labelled[line.Text] {
			t.Errorf("no label for %s %q", line.At[0], line.Text)
		}
	}
	for _, label := range labels {
		if !surveyed[label.Text] {
			t.Errorf("label for a line the survey does not list: %q", label.Text)
		}
	}
}

func TestSkillListsTheFormsInRankOrder(t *testing.T) {
	skill, err := os.ReadFile(skillPath)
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

func surveyRecords(t *testing.T, target string) []record {
	t.Helper()
	var output bytes.Buffer
	if err := survey([]string{target}, &output); err != nil {
		t.Fatal(err)
	}
	var records []record
	decoder := json.NewDecoder(&output)
	for decoder.More() {
		var line record
		if err := decoder.Decode(&line); err != nil {
			t.Fatal(err)
		}
		records = append(records, line)
	}
	return records
}

// ROOT in the verdicts stands for the temporary directory, which also holds agent.md as an enforcer file.
func auditFiles(t *testing.T, surveyed []record, verdicts string) (surveyPath, verdictsPath, root string) {
	t.Helper()
	var surveyLines bytes.Buffer
	if err := writeJSONLines(&surveyLines, surveyed); err != nil {
		t.Fatal(err)
	}
	root = t.TempDir()
	writeIn := func(name, content string) string {
		path := filepath.Join(root, name)
		if err := os.WriteFile(path, []byte(content), fileMode); err != nil {
			t.Fatal(err)
		}
		return path
	}
	writeIn("agent.md", "tools: read\n")
	surveyPath = writeIn("survey.jsonl", surveyLines.String())
	verdictsPath = writeIn("verdicts.jsonl", strings.ReplaceAll(verdicts, "ROOT", root))
	return surveyPath, verdictsPath, root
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
