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
go install .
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

## CLI

The skill runs both commands; the agent writes the verdicts between them.

| Command | Prints |
|---|---|
| `toolify survey [target...]` | One JSON record per line: instruction lines merged by text, tool lists, LLM call sites, enforcement paths |
| `toolify report <survey> <verdicts>` | The ranked report, or every reason the verdicts were rejected |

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
| Changes | Ranked by damage of one violation: what to build, where it goes, the constraints it holds, the prose that can go, the bypass left |
| Unverified mechanism | Passes whose enforcement point was not found in the project or the harness docs |
| Already hard | Rules something already enforces; their prose can shrink to one line |
| Counts | Listed = dropped + kept as prose + already hard + passed |

## Compared with

| Tool | Reads | Proposes |
|---|---|---|
| [rules-to-guards](https://github.com/RyanAlberts/best-of-Agent-Harnesses/tree/main/skills/rules-to-guards) | `AGENTS.md`, `CLAUDE.md` + session history | Pre-tool hooks, replay-tested |
| [claudemd-prove-it](https://github.com/brefledev/claudemd-prove-it) | `CLAUDE.md` + Claude Code settings | Which rules a hook or permission already backs |
| [misfire](https://github.com/ek33450505/misfire) | `CLAUDE.md` + session history | Hooks for the rules agents break most |
| toolify | Skills, agent definitions, instruction files, LLM calls in code | Tool lists, schemas, scripts, project code, hooks, validators, CI checks |

Use one of the first three when you want a working hook today or violation counts from your sessions; toolify reads no session history.

## Limits

- Reports only: it builds nothing and edits nothing.
- A rule without a marker word (`never`, `must`, `only`, …) is not listed.
- LLM calls through a house wrapper or an SDK the survey does not name are missed unless the request names the wrapper.
- A rule the model never breaks ranks like one it breaks daily.
- Harness mechanisms are verified per harness: a hard form found only in another harness's docs goes under "Unverified mechanism".
- Status: experimental; tested by hand on three projects.
