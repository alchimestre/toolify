package main

import (
	"cmp"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"slices"
	"strings"
)

const (
	verdictDropped = "dropped"
	verdictProse   = "prose"
	verdictHard    = "hard"
	verdictPass    = "pass"
)

var (
	// Rank order. The Hard forms tables in SKILL.md list the same names in the same order.
	forms = []string{
		"tool_list", "default_arg", "script", "tool_precondition", "teardown", "arg_schema",
		"tool_step", "done_check", "deny_rule", "counter", "output_validator", "content_check",
		"code_does_work", "lookup_key", "code_sequence", "answer_enum", "structured_output",
		"rendered_document", "code_verifies", "typed_action", "stored_answer",
	}
	// Rank order.
	damages = []string{"irreversible", "reversible"}
)

type entry struct {
	ID         string `json:"id"`
	Verdict    string `json:"verdict"`
	EnforcedBy string `json:"enforced_by"`
	Form       string `json:"form"`
	Change     string `json:"change"`
	At         string `json:"at"`
	Text       string `json:"text"`
	Build      string `json:"build"`
	LivesIn    string `json:"lives_in"`
	LookedFor  string `json:"looked_for"`
	Damage     string `json:"damage"`
	ProseAfter string `json:"prose_after"`
	BypassLeft string `json:"bypass_left"`
}

type judged struct {
	record
	verdict *entry
}

type change struct {
	entry
	holds []*judged
}

type audit struct {
	candidates []*judged
	byID       map[string]*judged
	changes    []*change
	byName     map[string]*change
	problems   []string
}

func report(surveyPath, verdictsPath string, out io.Writer) error {
	records, err := readJSONLines[record](surveyPath)
	if err != nil {
		return err
	}
	entries, err := readJSONLines[entry](verdictsPath)
	if err != nil {
		return err
	}
	review := newAudit(records)
	for _, line := range entries {
		review.apply(line)
	}
	review.settle()
	if len(review.problems) > 0 {
		return fmt.Errorf("verdicts rejected, fix each and rerun:\n- %s", strings.Join(review.problems, "\n- "))
	}
	_, err = io.WriteString(out, review.render())
	return err
}

func readJSONLines[T any](path string) ([]T, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	decoder := json.NewDecoder(file)
	decoder.DisallowUnknownFields()
	var values []T
	for decoder.More() {
		var value T
		if err := decoder.Decode(&value); err != nil {
			return nil, fmt.Errorf("%s: record %d: %w", path, len(values)+1, err)
		}
		values = append(values, value)
	}
	return values, nil
}

func newAudit(records []record) *audit {
	review := &audit{byID: map[string]*judged{}, byName: map[string]*change{}}
	for _, surveyed := range records {
		if surveyed.Kind == kindCandidate {
			review.add(surveyed)
		}
	}
	return review
}

func (review *audit) add(candidate record) *judged {
	added := &judged{record: candidate}
	review.candidates = append(review.candidates, added)
	review.byID[candidate.ID] = added
	return added
}

func (review *audit) reject(format string, args ...any) {
	review.problems = append(review.problems, fmt.Sprintf(format, args...))
}

func (review *audit) apply(line entry) {
	switch {
	case line.ID != "":
		review.judge(line)
	case line.Change != "":
		review.define(line)
	default:
		review.reject("a record has neither id nor change")
	}
}

func (review *audit) judge(line entry) {
	candidate, surveyed := review.byID[line.ID]
	switch {
	case !surveyed && (line.At == "" || line.Text == ""):
		review.reject("%s: not in the survey; a candidate you add needs at and text", line.ID)
		return
	case !surveyed:
		candidate = review.add(record{Kind: kindCandidate, ID: line.ID, Text: line.Text, At: []string{line.At}})
	case candidate.verdict != nil:
		review.reject("%s: two verdicts", line.ID)
		return
	}
	candidate.verdict = &line
	review.checkVerdict(line)
}

func (review *audit) checkVerdict(line entry) {
	switch line.Verdict {
	case verdictDropped, verdictProse:
	case verdictHard:
		if line.EnforcedBy == "" {
			review.reject("%s: verdict hard needs enforced_by", line.ID)
		}
	case verdictPass:
		if line.Change == "" {
			review.reject("%s: verdict pass needs change", line.ID)
		}
		if !slices.Contains(forms, line.Form) {
			review.reject("%s: form %q is not a name from the Hard forms tables", line.ID, line.Form)
		}
	default:
		review.reject("%s: verdict %q is not dropped, prose, hard or pass", line.ID, line.Verdict)
	}
}

func (review *audit) define(line entry) {
	if _, defined := review.byName[line.Change]; defined {
		review.reject("change %s: defined twice", line.Change)
		return
	}
	defined := &change{entry: line}
	review.changes = append(review.changes, defined)
	review.byName[line.Change] = defined
	if line.Build == "" {
		review.reject("change %s: build is empty", line.Change)
	}
	if (line.LivesIn == "") == (line.LookedFor == "") {
		review.reject("change %s: give lives_in, or looked_for when the mechanism was not found", line.Change)
	}
	if !slices.Contains(damages, line.Damage) {
		review.reject("change %s: damage %q is not %s", line.Change, line.Damage, strings.Join(damages, " or "))
	}
}

func (review *audit) settle() {
	for _, candidate := range review.candidates {
		review.settleCandidate(candidate)
	}
	for _, defined := range review.changes {
		if len(defined.holds) == 0 {
			review.reject("change %s: no pass verdict names it", defined.Change)
		}
	}
}

func (review *audit) settleCandidate(candidate *judged) {
	if candidate.verdict == nil && candidate.InFence {
		candidate.verdict = &entry{ID: candidate.ID, Verdict: verdictDropped}
	}
	if candidate.verdict == nil {
		review.reject("%s: no verdict (%s)", candidate.ID, candidate.At[0])
		return
	}
	named := candidate.verdict.Change
	if candidate.verdict.Verdict != verdictPass || named == "" {
		return
	}
	holder, defined := review.byName[named]
	if !defined {
		review.reject("%s: change %q is not defined", candidate.ID, named)
		return
	}
	holder.holds = append(holder.holds, candidate)
}

func (review *audit) render() string {
	review.rankChanges()
	var verified, unverified []*change
	for _, ranked := range review.changes {
		if ranked.LookedFor == "" {
			verified = append(verified, ranked)
			continue
		}
		unverified = append(unverified, ranked)
	}
	var page strings.Builder
	writeChanges(&page, "Changes", verified)
	writeChanges(&page, "Unverified mechanism", unverified)
	review.writeAlreadyHard(&page)
	review.writeCounts(&page)
	return page.String()
}

func (review *audit) rankChanges() {
	slices.SortStableFunc(review.changes, func(left, right *change) int {
		return cmp.Or(
			cmp.Compare(slices.Index(damages, left.Damage), slices.Index(damages, right.Damage)),
			cmp.Compare(len(right.holds), len(left.holds)),
			cmp.Compare(right.emphasis(), left.emphasis()),
			cmp.Compare(left.firstForm(), right.firstForm()),
		)
	})
}

func (ranked *change) emphasis() int {
	total := 0
	for _, held := range ranked.holds {
		total += held.Emphasis
	}
	return total
}

func (ranked *change) firstForm() int {
	first := len(forms)
	for _, held := range ranked.holds {
		first = min(first, slices.Index(forms, held.verdict.Form))
	}
	return first
}

func (candidate *judged) cite() string {
	return fmt.Sprintf("`%s` \"%s\"", strings.Join(candidate.At, "`, `"), oneLine(candidate.Text))
}

// One item per line: a harness that cuts long tool output lines would cut a table row holding several constraints.
func writeChanges(page *strings.Builder, title string, changes []*change) {
	writeHeading(page, title, len(changes))
	for index, ranked := range changes {
		fmt.Fprintf(page, "%d. **%s**\n", index+1, oneLine(ranked.Build))
		writeField(page, "Lives in", ranked.LivesIn)
		writeField(page, "Looked for", ranked.LookedFor)
		page.WriteString("   - Holds:\n")
		for _, held := range ranked.holds {
			fmt.Fprintf(page, "     - %s\n", held.cite())
		}
		writeField(page, "Prose after", ranked.ProseAfter)
		writeField(page, "Bypass left", ranked.BypassLeft)
	}
	page.WriteString("\n")
}

func (review *audit) writeAlreadyHard(page *strings.Builder) {
	var items []string
	for _, candidate := range review.candidates {
		if candidate.verdict.Verdict == verdictHard {
			enforcedBy := oneLine(candidate.verdict.EnforcedBy)
			items = append(items, fmt.Sprintf("- %s\n  - Enforced by: %s\n", candidate.cite(), enforcedBy))
		}
	}
	writeHeading(page, "Already hard", len(items))
	page.WriteString(strings.Join(items, ""))
	page.WriteString("\n")
}

func (review *audit) writeCounts(page *strings.Builder) {
	tally := map[string]int{}
	for _, candidate := range review.candidates {
		tally[candidate.verdict.Verdict]++
	}
	page.WriteString("## Counts\n\n")
	page.WriteString("| Listed | Dropped | Kept as prose | Already hard | Passed |\n")
	page.WriteString("| --- | --- | --- | --- | --- |\n")
	fmt.Fprintf(page, "| %d | %d | %d | %d | %d |\n",
		len(review.candidates), tally[verdictDropped], tally[verdictProse], tally[verdictHard], tally[verdictPass])
}

func writeHeading(page *strings.Builder, title string, itemCount int) {
	fmt.Fprintf(page, "## %s\n\n", title)
	if itemCount == 0 {
		page.WriteString("None.\n")
	}
}

func writeField(page *strings.Builder, label, value string) {
	if value != "" {
		fmt.Fprintf(page, "   - %s: %s\n", label, oneLine(value))
	}
}

func oneLine(value string) string {
	return strings.ReplaceAll(value, "\n", " ")
}
