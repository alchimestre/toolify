package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
)

const (
	exitFailure       = 1
	exitUsage         = 2
	surveyAndVerdicts = 2
	scoreArgCount     = 3
	defaultTarget     = "."
	usageDescription  = `usage:
  toolify survey [target...]
      print the candidates as JSON lines (default target: the current directory)
  toolify report [-breaks <counts.json>] <survey> <verdicts>
      check the verdicts and print the report
  toolify ledger <survey> <verdicts> [project]
      print the verdicts keyed by text, to save as <project>/toolify.ledger.jsonl
      (default project: the current directory)
  toolify check [ledger]
      fail when the enforcer of a hard constraint is gone (default: toolify.ledger.jsonl)
  toolify score <survey> <verdicts> <reference>
      print how far the verdicts agree with a ledger or a labels file`
)

var (
	errUsage = errors.New(usageDescription)
	commands = map[string]func([]string) error{
		"survey": runSurvey,
		"report": runReport,
		"ledger": runLedger,
		"check":  runCheck,
		"score":  runScore,
	}
)

func main() {
	err := run(os.Args[1:])
	if err == nil {
		return
	}
	fmt.Fprintln(os.Stderr, err)
	if errors.Is(err, errUsage) {
		os.Exit(exitUsage)
	}
	os.Exit(exitFailure)
}

func run(args []string) error {
	if len(args) == 0 {
		return errUsage
	}
	command, known := commands[args[0]]
	if !known {
		return errUsage
	}
	return command(args[1:])
}

func runSurvey(targets []string) error {
	if len(targets) == 0 {
		targets = []string{defaultTarget}
	}
	return survey(targets, os.Stdout)
}

func runReport(args []string) error {
	flags := flag.NewFlagSet("report", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	breaksPath := flags.String("breaks", "", "")
	if err := flags.Parse(args); err != nil {
		return errUsage
	}
	paths := flags.Args()
	if len(paths) != surveyAndVerdicts {
		return errUsage
	}
	return report(paths[0], paths[1], *breaksPath, os.Stdout)
}

func runLedger(paths []string) error {
	projectRoot := "."
	switch len(paths) {
	case surveyAndVerdicts:
	case surveyAndVerdicts + 1:
		projectRoot = paths[surveyAndVerdicts]
	default:
		return errUsage
	}
	return ledger(paths[0], paths[1], projectRoot, os.Stdout)
}

func runCheck(paths []string) error {
	switch len(paths) {
	case 0:
		return check(ledgerName, os.Stdout)
	case 1:
		return check(paths[0], os.Stdout)
	}
	return errUsage
}

func runScore(paths []string) error {
	if len(paths) != scoreArgCount {
		return errUsage
	}
	return score(paths[0], paths[1], paths[2], os.Stdout)
}
