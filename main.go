package main

import (
	"errors"
	"fmt"
	"os"
)

const (
	exitFailure      = 1
	exitUsage        = 2
	reportArgCount   = 2
	defaultTarget    = "."
	usageDescription = `usage:
  toolify survey [target...]           print the candidates as JSON lines (default target: the current directory)
  toolify report <survey> <verdicts>   check the verdicts and print the report`
)

var errUsage = errors.New(usageDescription)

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
	command, rest := args[0], args[1:]
	switch command {
	case "survey":
		return runSurvey(rest)
	case "report":
		return runReport(rest)
	}
	return errUsage
}

func runSurvey(targets []string) error {
	if len(targets) == 0 {
		targets = []string{defaultTarget}
	}
	return survey(targets, os.Stdout)
}

func runReport(paths []string) error {
	if len(paths) != reportArgCount {
		return errUsage
	}
	return report(paths[0], paths[1], os.Stdout)
}
