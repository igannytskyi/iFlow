---
name: iflow
description: Carry a change through iFlow — intent, specification, plan, admission, execution, assurance, landing. Use when the user says /iflow, asks to start or continue a change under iFlow, wants a specification with acceptance criteria written before execution, wants to admit or hold work, wants a verdict on a candidate, or asks for the status of a change. Also use when they ask to check a change folder against the rules.
---

# iFlow

Carry one change through the path: intent, specification, plan, admission, execution, assurance, landing.

**The rules that bind you are in [AGENTS.md](../../../AGENTS.md), and they are not repeated here.** Read it before writing anything. Read `docs/method/conventions.md` for every code, and `docs/method/rules.md` for what will be checked and what deliberately will not.

One change lives in `changes/<slug>/` as seven JSON documents written in order, each in the shape of its type in `internal/method/meta` and checked when it is written, plus the append-only `record.jsonl`. AGENTS.md says how they are written; the Markdown beside each is rendered for people and never read back.

## Verbs

| Verb | Writes |
|---|---|
| `intent` | `00-intent.json` |
| `plan` | `01-specification.json`, `02-plan.json` |
| `admit` | `03-admission.json` |
| `run` | `04-execution.json` |
| `verify` | `05-assurance.json` |
| `land` | `06-landing.json` |
| `status` | — runs `iflow check --status` and reports where the change stands and what blocks it |
| `check` | — runs `iflow check changes/<slug>` and reports it verbatim |

Every verb appends its crossing to `record.jsonl`.

## Before you present anything

Run the check and report what it says, including when it passes. A verdict, a landing or a status presented without it is not finished work.
