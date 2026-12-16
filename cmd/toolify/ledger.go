package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

const (
	ledgerName = "toolify.ledger.jsonl"
	percent    = 100
)

// A pass stays out: it needs a change, which only a fresh verdict can name.
var settledVerdicts = []string{verdictDropped, verdictProse, verdictHard}

type breakCounts struct {
	Rules []struct {
		Source     string `json:"source"`
		Violations int    `json:"violations"`
	} `json:"rules"`
}

type agreement struct {
	labelled    int
	sameVerdict int
	bothPass    int
	sameForm    int
	differences []string
}

func ledger(surveyPath, verdictsPath, projectRoot string, out io.Writer) error {
	review, err := loadAudit(surveyPath, verdictsPath)
	if err != nil {
		return err
	}
	var lines []entry
	for _, candidate := range review.candidates {
		if candidate.added {
			continue
		}
		given := candidate.verdict
		lines = append(lines, entry{
			Text:         candidate.Text,
			Verdict:      given.Verdict,
			Form:         given.Form,
			EnforcedBy:   given.EnforcedBy,
			EnforcerFile: relativeTo(projectRoot, given.EnforcerFile),
			EnforcerText: given.EnforcerText,
		})
	}
	return writeJSONLines(out, lines)
}

func check(ledgerPath string, out io.Writer) error {
	lines, err := readJSONLines[entry](ledgerPath)
	if err != nil {
		return err
	}
	var problems []string
	hardCount := 0
	ledgerDirectory := filepath.Dir(ledgerPath)
	for _, line := range lines {
		if line.Verdict != verdictHard {
			continue
		}
		hardCount++
		line.EnforcerFile = inDirectory(ledgerDirectory, line.EnforcerFile)
		if problem := enforcerProblem(line); problem != "" {
			problems = append(problems, fmt.Sprintf("%q: %s", line.Text, problem))
		}
	}
	if len(problems) > 0 {
		return fmt.Errorf("enforcers gone:\n- %s", strings.Join(problems, "\n- "))
	}
	_, err = fmt.Fprintf(out, "%d hard constraints, every enforcer present\n", hardCount)
	return err
}

func enforcerProblem(line entry) string {
	if line.EnforcerFile == "" {
		return "enforcer_file is empty"
	}
	if _, err := os.Stat(line.EnforcerFile); err != nil {
		return fmt.Sprintf("enforcer_file %s does not exist", line.EnforcerFile)
	}
	if line.EnforcerText == "" {
		return ""
	}
	content, err := os.ReadFile(line.EnforcerFile)
	if err != nil || !strings.Contains(string(content), line.EnforcerText) {
		return fmt.Sprintf("enforcer_file %s does not contain %q", line.EnforcerFile, line.EnforcerText)
	}
	return ""
}

// A path outside the project stays as given: a chain of ".." breaks when the project moves.
func relativeTo(projectRoot, path string) string {
	absoluteRoot, rootErr := filepath.Abs(projectRoot)
	absolutePath, pathErr := filepath.Abs(path)
	if path == "" || rootErr != nil || pathErr != nil {
		return path
	}
	relative, err := filepath.Rel(absoluteRoot, absolutePath)
	if err != nil || !filepath.IsLocal(relative) {
		return path
	}
	return relative
}

func inDirectory(directory, path string) string {
	if path == "" || filepath.IsAbs(path) {
		return path
	}
	return filepath.Join(directory, path)
}

func applyLedger(records []record, targets []string) error {
	settled, err := settledByText(targets)
	if err != nil {
		return err
	}
	for index := range records {
		line, known := settled[records[index].Text]
		if records[index].Kind != kindCandidate || !known {
			continue
		}
		records[index].LedgerVerdict = line.Verdict
		records[index].EnforcedBy = line.EnforcedBy
		records[index].EnforcerFile = line.EnforcerFile
		records[index].EnforcerText = line.EnforcerText
	}
	return nil
}

func settledByText(targets []string) (map[string]entry, error) {
	settled := map[string]entry{}
	for _, target := range targets {
		info, err := os.Stat(target)
		if err != nil || !info.IsDir() {
			continue
		}
		lines, err := readJSONLines[entry](filepath.Join(target, ledgerName))
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, err
		}
		for _, line := range lines {
			if slices.Contains(settledVerdicts, line.Verdict) {
				line.EnforcerFile = inDirectory(target, line.EnforcerFile)
				settled[line.Text] = line
			}
		}
	}
	return settled, nil
}

func (review *audit) countBreaks(path string) error {
	content, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	var counts breakCounts
	if err := json.Unmarshal(content, &counts); err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	for _, candidate := range review.candidates {
		for _, rule := range counts.Rules {
			if candidate.isAt(rule.Source) {
				candidate.breaks += rule.Violations
			}
		}
	}
	review.breaksCounted = true
	return nil
}

// shortcut: a rule is tied to a candidate by its source file:line only, so a line that moved since the count scores 0; match on text when that bites.
func (candidate *judged) isAt(source string) bool {
	if source == "" {
		return false
	}
	wanted := filepath.Clean(source)
	return slices.ContainsFunc(candidate.At, func(ref string) bool {
		place := filepath.Clean(ref)
		return place == wanted || strings.HasSuffix(place, string(filepath.Separator)+wanted)
	})
}

func score(surveyPath, verdictsPath, referencePath string, out io.Writer) error {
	review, err := loadAudit(surveyPath, verdictsPath)
	if err != nil {
		return err
	}
	reference, err := readJSONLines[entry](referencePath)
	if err != nil {
		return err
	}
	expectedByText := map[string]entry{}
	for _, line := range reference {
		expectedByText[line.Text] = line
	}
	var tally agreement
	for _, candidate := range review.candidates {
		expected, labelled := expectedByText[candidate.Text]
		if labelled && !candidate.added {
			tally.compare(candidate, expected)
		}
	}
	if tally.labelled == 0 {
		return fmt.Errorf("no surveyed candidate is in %s", referencePath)
	}
	_, err = io.WriteString(out, tally.summary())
	return err
}

func (tally *agreement) compare(candidate *judged, expected entry) {
	given := candidate.verdict
	tally.labelled++
	if given.Verdict != expected.Verdict {
		tally.differ(candidate, expected.Verdict, given.Verdict)
		return
	}
	tally.sameVerdict++
	if given.Verdict != verdictPass {
		return
	}
	tally.bothPass++
	if given.Form != expected.Form {
		tally.differ(candidate, "form "+expected.Form, given.Form)
		return
	}
	tally.sameForm++
}

func (tally *agreement) differ(candidate *judged, expected, given string) {
	line := fmt.Sprintf("- %s: expected %s, got %s\n", candidate.cite(), expected, given)
	tally.differences = append(tally.differences, line)
}

func (tally *agreement) summary() string {
	var page strings.Builder
	fmt.Fprintf(&page, "Verdicts agree: %d of %d (%d%%)\n",
		tally.sameVerdict, tally.labelled, percent*tally.sameVerdict/tally.labelled)
	if tally.bothPass > 0 {
		fmt.Fprintf(&page, "Forms agree: %d of %d shared passes (%d%%)\n",
			tally.sameForm, tally.bothPass, percent*tally.sameForm/tally.bothPass)
	}
	page.WriteString(strings.Join(tally.differences, ""))
	return page.String()
}
