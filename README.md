<p align="center">
  <img src="./assets/readme/hero.svg" width="100%" alt="toolify: a prose rule, NEVER push --force, becomes a hook that blocks the command">
</p>

An agent skill that finds every result a model is told to get right — a must/never line in a skill or agent definition, an instruction in an LLM prompt, an answer format the code then repairs — and ranks the code or config changes that would guarantee it instead. It reports only: it never edits the project it audits.

## Install

| Requirement | Install |
|---|---|
| An agent that loads skills (omp, Claude Code, Codex, …) | — |
| `rg` (ripgrep) | `brew install ripgrep` |
| `go` 1.24 or newer | `brew install go` |

1. Clone the repo.

```sh
git clone https://github.com/alchimestre/toolify.git
```

2. Install the `toolify` CLI from the clone. `$(go env GOPATH)/bin` must be on `PATH`.

```sh
go install ./cmd/toolify
```

3. Register `skills/` with your agent.

| Agent | Step |
|---|---|
| omp | Add the clone's `skills` path to `skills.customDirectories` in its `config.yml` |
| Claude Code | Symlink `skills/toolify` into `~/.claude/skills/` |
| Others | Point the agent's skill directory at `skills/` |

4. Start a new session.

## Use

Ask the agent, from the project root:

```text
toolify this project
```

Or narrow the target:

```text
toolify the agent definitions in agents/
```

Or rank with recorded breaks, where `counts.json` is the `count --json` output of [rules-to-guards](https://github.com/RyanAlberts/best-of-Agent-Harnesses/tree/main/skills/rules-to-guards):

```text
toolify this project with the break counts in counts.json
```

## CLI

The skill runs `survey` and `report`; the agent writes the verdicts between them. Run both from the project root: `report` resolves each `enforcer_file` against the current directory.

| Command | Prints |
|---|---|
| `toolify survey [target...]` | One JSON record per line: instruction lines merged by text, tool lists, LLM call sites, enforcement paths |
| `toolify report [-breaks <counts.json>] <survey> <verdicts>` | The ranked report, or every reason the verdicts were rejected |
| `toolify ledger <survey> <verdicts> [project]` | The verdicts keyed by line text, each enforcer path relative to the project directory |
| `toolify check [ledger]` | An error for each hard constraint whose enforcer is gone |
| `toolify score <survey> <verdicts> <reference>` | Agreement of the verdicts with a labels file or another run's ledger |

## Ledger

A ledger keeps the verdicts between runs. The next survey marks the lines it settles, and `toolify check` fails when the file that enforces a hard constraint is gone.

1. Save it in the project directory, with the command the report prints under "Next run".

```sh
toolify ledger <survey> <verdicts> <project> > <project>/toolify.ledger.jsonl
```

2. Commit `toolify.ledger.jsonl`.
3. Run the check in CI, from the project directory.

```sh
toolify check
```

## Score a run

1. Run the skill on the corpus.

```text
toolify testdata/corpus/project
```

2. Compare its verdicts with a reference.

```sh
toolify score <survey> <verdicts> testdata/corpus/labels.jsonl
```

| Reference | Measures |
|---|---|
| `testdata/corpus/labels.jsonl` | Agreement with the 56 labelled lines of the corpus |
| The `toolify ledger` output of another run | Stability between two runs |

## How it works

```mermaid
flowchart LR
  A["Instruction lines<br/>must / never in .md"] --> G{4 gates}
  B["LLM calls in code<br/>prompt + answer parsing"] --> G
  C["Hard today<br/>CI, hooks, scripts"] --> G
  G -->|pass| H[Hard form]
  H --> L["Where it lives<br/>project code first,<br/>then harness"]
  L --> M[One change per place]
  M --> R[Ranked report]
```

| Gate | A candidate passes when |
|---|---|
| `constraint` | It tells a model what to do, or code depends on the form of a model's answer |
| `checkable` | A program can do the work, or spot a violation without knowing intent |
| `not yet hard` | Nothing prevents or refuses it today |
| `chokepoint` | Every way to break it passes one point the project or harness controls |

## What it proposes

Earlier rows take the decision away from the model; later rows reject a wrong answer.

| Soft constraint | Hard form |
|---|---|
| "Never edits", "read-only" | Remove the tool from the agent's tool list |
| "Run A, then B, then report C" | One script that runs the sequence |
| "Never run two passes at once" | The project's own tool refuses, with an error that names the fix |
| "`effort` is low, medium or high" | Enum in the tool schema |
| "Never force push", "do not edit `dist/`" | Pre-tool hook or permission deny rule |
| "Return exactly this JSON" | Output schema, or a validator that rejects with the reason |
| Prompt asks to count, sort or format | Code does it; the model returns only the judged part |
| Prompt asks for JSON, code strips fences and retries | Structured output, validated once, failure raised |
| Answer passed to a shell or a query | Model picks a typed action from an allowlist; code builds the command |

The full tables, gates and report format are in [`skills/toolify/SKILL.md`](skills/toolify/SKILL.md).

## Report

| Section | Holds |
|---|---|
| Changes | Ranked by damage of one violation, then by recorded breaks: what to build, where it goes, the constraints it holds, the command that proves it, the prose that can go, the bypass left |
| Unverified mechanism | Passes whose enforcement point was not found in the project or the harness docs |
| Already hard | Rules something already enforces; their prose can shrink to one line |
| Counts | Listed = dropped + kept as prose + already hard + passed |
| Next run | The command that saves the verdicts as the ledger |

## Compared with

| Tool | Reads | Proposes |
|---|---|---|
| [rules-to-guards](https://github.com/RyanAlberts/best-of-Agent-Harnesses/tree/main/skills/rules-to-guards) | `AGENTS.md`, `CLAUDE.md` + session history | Pre-tool hooks, replay-tested |
| [claudemd-prove-it](https://github.com/brefledev/claudemd-prove-it) | `CLAUDE.md` + Claude Code settings | Which rules a hook or permission already backs |
| [misfire](https://github.com/ek33450505/misfire) | `CLAUDE.md` + session history | Hooks for the rules agents break most |
| toolify | Skills, agent definitions, instruction files, LLM calls in code | Tool lists, schemas, scripts, project code, hooks, validators, CI checks |

Use one of the first three when you want a working hook today or violation counts from your sessions; toolify counts no breaks itself and ranks with the counts of rules-to-guards when given them.

## Limits

- Reports only: it builds nothing and edits nothing.
- A rule without a marker word (`never`, `must`, `only`, …) is listed only as a list item that starts with an imperative verb or `No`.
- A prompt outside Markdown is read only in a `prompt/` or `prompts/` directory, or when its file name contains `prompt`.
- LLM calls through a house wrapper or an SDK the survey does not name are missed unless the request names the wrapper.
- Without a break-count file, a rule the model never breaks ranks like one it breaks daily.
- A break count reaches a rule through its `source` file and line: a line that moved since the count scores 0.
- An enforcer outside the project directory is stored as written: `toolify check` finds it on that machine only.
- Harness mechanisms are verified per harness: a hard form found only in another harness's docs goes under "Unverified mechanism".
- Status: experimental. Two runs on the corpus gave the same verdict on all 56 lines and the same `form` on 30 of 34 shared passes. One run on a 139-candidate agent project listed 9 changes, 5 unverified, 41 already hard.
- The corpus labels were corrected from those two runs: their agreement with the labels (55 of 56) is not a held-out score.
