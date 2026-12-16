package main

import (
	"cmp"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

const (
	kindCandidate   = "candidate"
	kindToolList    = "tool_list"
	kindLLMCall     = "llm_call"
	kindEnforcement = "enforcement"

	markerWords = `(?i)\b(never|must|always|do not|don.t|should not|shouldn.t|only|at most|no more than|exactly|required|forbidden|avoid|refuse\w*)\b`
	toolListKey = `(?i)^(tools|allowed-tools|disallowed-tools):`
	// Case-sensitive on purpose: a lower-case `- name:` or `- run:` is a YAML key, not an instruction.
	imperativeItem   = `^\s*(?:[-*]|\d+\.)\s+(?:\*\*)?(Use|Keep|Write|Run|Prefer|Put|Add|Ask|Read|Return|Report|Leave|Take|Follow|Describe|Omit|Skip|Give|Verify|Include|Preserve|Treat|Wrap|Delete|Install|Stop|Check|Pass|Set|Call|Name|State|Mark|Cut|Drop|Show|List|No)\s`
	descriptionStart = `(?i)(\bdescription["']?\s*[:=]|\.describe\()\s*\w?["'\x60]`
	setOfValues      = `(?i)\bone of\b`

	candidateIDPrefix = "c"
	criticalOpen      = "<critical>"
	criticalClose     = "</critical>"
	yamlItemPrefix    = "- "
	rgNoMatch         = 1
	allMatches        = -1
)

var (
	marker   = regexp.MustCompile(markerWords)
	toolList = regexp.MustCompile(toolListKey)

	codeFileGlobs = []string{
		"-g", "*.{py,ts,tsx,js,mjs,go,rs,sh}",
		"-g", "!**/{test,tests,__tests__}/**",
		"-g", "!testdata/",
		"-g", "!*.{test,spec}.*",
		"-g", "!*_test.go",
	}

	fenceDelimiters  = []string{"```", "~~~"}
	enforcementPaths = []string{
		".github/workflows", ".pre-commit-config.yaml", "lefthook.yml", ".husky",
		".claude", ".omp", ".codex", ".cursor",
	}
)

type record struct {
	Kind     string   `json:"kind"`
	ID       string   `json:"id,omitempty"`
	Text     string   `json:"text,omitempty"`
	At       []string `json:"at"`
	InFence  bool     `json:"in_fence,omitempty"`
	Emphasis int      `json:"emphasis,omitempty"`

	LedgerVerdict string `json:"verdict,omitempty"`
	EnforcedBy    string `json:"enforced_by,omitempty"`
	EnforcerFile  string `json:"enforcer_file,omitempty"`
	EnforcerText  string `json:"enforcer_text,omitempty"`
}

type hit struct {
	file   string
	line   int
	text   string
	inCode bool
}

func (found hit) ref() string {
	return found.file + ":" + strconv.Itoa(found.line)
}

type place struct {
	hit
	fenced   bool
	critical bool
}

type fileLayout struct {
	lines    []string
	fenced   []bool
	critical []bool
}

func survey(targets []string, out io.Writer) error {
	instructions, err := instructionHits(targets)
	if err != nil {
		return err
	}
	records, err := instructionRecords(instructions)
	if err != nil {
		return err
	}
	if err := applyLedger(records, targets); err != nil {
		return err
	}
	calls, err := ripgrep(llmCallArgs(targets))
	if err != nil {
		return err
	}
	for _, call := range calls {
		lead := record{Kind: kindLLMCall, Text: strings.TrimSpace(call.text), At: []string{call.ref()}}
		records = append(records, lead)
	}
	records = append(records, enforcementRecords(targets)...)
	return writeJSONLines(out, records)
}

func instructionHits(targets []string) ([]hit, error) {
	var all []hit
	for _, args := range instructionArgs(targets) {
		hits, err := ripgrep(args)
		if err != nil {
			return nil, err
		}
		all = append(all, hits...)
	}
	described, err := ripgrep(describedArgs(targets))
	if err != nil {
		return nil, err
	}
	for _, found := range described {
		found.inCode = true
		all = append(all, found)
	}
	slices.SortFunc(all, func(left, right hit) int {
		return cmp.Or(strings.Compare(left.file, right.file), cmp.Compare(left.line, right.line))
	})
	return slices.Compact(all), nil
}

// rg lets a later glob override an earlier one: the include globs must stay ahead of the exclusions.
func instructionArgs(targets []string) [][]string {
	tracked := []string{"-g", "*.{md,mdc}"}
	gitIgnored := []string{
		"--no-ignore",
		"-g", "{AGENTS,CLAUDE,CLAUDE.local,GEMINI,SKILL}.md",
		"-g", "**/{agent,agents,rules,commands}/*.{md,mdc}",
	}
	promptFiles := []string{
		"-g", "*.prompt",
		"-g", "*prompt*.{txt,yaml,yml,json,toml,j2,jinja}",
		"-g", "**/{prompt,prompts}/**/*.{txt,yaml,yml,json,toml,j2,jinja}",
	}
	soft := []string{
		"-L", "--hidden",
		"-g", "!{README,CHANGELOG,LICENSE}*",
		"-g", "!{.git,.scratch,.venv,venv,node_modules,vendor,dist,build,docs,testdata}/",
		"-e", markerWords,
		"-e", toolListKey,
		"-e", imperativeItem,
		"--",
	}
	return [][]string{
		slices.Concat(tracked, soft, targets),
		slices.Concat(gitIgnored, soft, targets),
		slices.Concat(promptFiles, soft, targets),
	}
}

func describedArgs(targets []string) []string {
	described := []string{
		"-L",
		"-e", descriptionStart + `.*` + markerWords,
		"-e", descriptionStart + `.*` + setOfValues,
		"--",
	}
	return slices.Concat(codeFileGlobs, described, targets)
}

func llmCallArgs(targets []string) []string {
	calls := []string{
		"-L",
		"-e", `\b(messages\.(create|stream)|chat\.completions|responses\.create|generate(Text|Object)|streamText|generate_?[cC]ontent|completion\(|(llm|model|chain|client|agent)\w*\.invoke\()`,
		"-e", `(api\.anthropic\.com|api\.openai\.com|openrouter\.ai|generativelanguage\.googleapis|localhost:11434|/v1/messages|/chat/completions)`,
		"-e", `\b(claude|omp|codex|gemini|ollama)["',]*\s+["']?(-p|--print|exec|run)\b`,
		"--",
	}
	return slices.Concat(codeFileGlobs, calls, targets)
}

func ripgrep(args []string) ([]hit, error) {
	fixed := []string{"--line-number", "--with-filename", "--null", "--no-heading", "--color", "never"}
	command := exec.Command("rg", slices.Concat(fixed, args)...)
	command.Stderr = os.Stderr
	output, err := command.Output()
	if errors.Is(err, exec.ErrNotFound) {
		return nil, errors.New("rg (ripgrep) is not on the PATH")
	}
	// rg exits non-zero for one unreadable path while still printing every other match.
	var exit *exec.ExitError
	usable := errors.As(err, &exit) && (exit.ExitCode() == rgNoMatch || len(output) > 0)
	if err != nil && !usable {
		return nil, fmt.Errorf("rg: %w", err)
	}
	return parseHits(string(output))
}

func parseHits(output string) ([]hit, error) {
	if output == "" {
		return nil, nil
	}
	var hits []hit
	for _, row := range strings.Split(strings.TrimSuffix(output, "\n"), "\n") {
		file, rest, _ := strings.Cut(row, "\x00")
		number, text, _ := strings.Cut(rest, ":")
		line, err := strconv.Atoi(number)
		if err != nil {
			return nil, fmt.Errorf("rg output not understood: %q", row)
		}
		hits = append(hits, hit{file: file, line: line, text: text})
	}
	return hits, nil
}

func instructionRecords(hits []hit) ([]record, error) {
	layouts := map[string]fileLayout{}
	placesByText := map[string][]place{}
	var textsInOrder []string
	var records []record
	for _, found := range hits {
		layout, err := layoutOf(layouts, found.file)
		if err != nil {
			return nil, err
		}
		lineIndex := found.line - 1
		if toolList.MatchString(found.text) {
			records = append(records, toolListRecord(found, layout))
			continue
		}
		text := strings.TrimSpace(found.text)
		if _, seen := placesByText[text]; !seen {
			textsInOrder = append(textsInOrder, text)
		}
		// A code file can hold a fence inside a string literal; only a document's fences mark an example.
		fenced := layout.fenced[lineIndex] && !found.inCode
		here := place{hit: found, fenced: fenced, critical: layout.critical[lineIndex]}
		placesByText[text] = append(placesByText[text], here)
	}
	for index, text := range textsInOrder {
		candidate := candidateRecord(text, placesByText[text])
		candidate.ID = candidateIDPrefix + strconv.Itoa(index+1)
		records = append(records, candidate)
	}
	return records, nil
}

func layoutOf(cache map[string]fileLayout, path string) (fileLayout, error) {
	if layout, cached := cache[path]; cached {
		return layout, nil
	}
	content, err := os.ReadFile(path)
	if err != nil {
		return fileLayout{}, err
	}
	layout := newFileLayout(strings.Split(string(content), "\n"))
	cache[path] = layout
	return layout, nil
}

func newFileLayout(lines []string) fileLayout {
	layout := fileLayout{lines: lines, fenced: make([]bool, len(lines)), critical: make([]bool, len(lines))}
	inFence, inCritical := false, false
	for index, line := range lines {
		trimmed := strings.TrimSpace(line)
		if isFenceDelimiter(trimmed) {
			inFence = !inFence
			layout.fenced[index] = true
			continue
		}
		// An inline mention of the tag in prose must not open a block: only a line that starts with it does.
		if strings.HasPrefix(trimmed, criticalOpen) {
			inCritical = true
		}
		layout.fenced[index] = inFence
		layout.critical[index] = inCritical
		if strings.Contains(line, criticalClose) {
			inCritical = false
		}
	}
	return layout
}

func isFenceDelimiter(trimmedLine string) bool {
	return slices.ContainsFunc(fenceDelimiters, func(delimiter string) bool {
		return strings.HasPrefix(trimmedLine, delimiter)
	})
}

func toolListRecord(found hit, layout fileLayout) record {
	key, value, _ := strings.Cut(found.text, ":")
	tools := strings.TrimSpace(value)
	if tools == "" {
		linesBelow := layout.lines[found.line:]
		tools = strings.Join(yamlListItems(linesBelow), ", ")
	}
	return record{
		Kind:    kindToolList,
		Text:    key + ": " + tools,
		At:      []string{found.ref()},
		InFence: layout.fenced[found.line-1],
	}
}

func yamlListItems(lines []string) []string {
	var items []string
	for _, line := range lines {
		item, isItem := strings.CutPrefix(strings.TrimSpace(line), yamlItemPrefix)
		if !isItem {
			break
		}
		items = append(items, strings.TrimSpace(item))
	}
	return items
}

func candidateRecord(text string, places []place) record {
	candidate := record{Kind: kindCandidate, Text: text, InFence: true}
	filesSeen := map[string]bool{}
	critical, restated := false, false
	for _, here := range places {
		candidate.At = append(candidate.At, here.ref())
		candidate.InFence = candidate.InFence && here.fenced
		critical = critical || here.critical
		restated = restated || filesSeen[here.file]
		filesSeen[here.file] = true
	}
	for _, emphasized := range []bool{hasCapitalMarker(text), critical, restated} {
		if emphasized {
			candidate.Emphasis++
		}
	}
	return candidate
}

func hasCapitalMarker(text string) bool {
	return slices.ContainsFunc(marker.FindAllString(text, allMatches), func(word string) bool {
		return word == strings.ToUpper(word)
	})
}

func enforcementRecords(targets []string) []record {
	var records []record
	for _, target := range targets {
		for _, name := range enforcementPaths {
			path := filepath.Join(target, name)
			if _, err := os.Stat(path); err == nil {
				records = append(records, record{Kind: kindEnforcement, At: []string{path}})
			}
		}
	}
	return records
}
