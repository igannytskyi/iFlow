# The specification, short and full

A specification says what a change is to do and how it is judged, so that agents who never speak to the person who asked can build it, and the person can accept it before they do. The author writes it in one of two forms. The **short** form is the default. The **full** form is kept, described here, to be returned to when a run asks for it.

## Why the short form

A specification is read by four parties, and each word is paid for four times: by the author who writes it, the reviewer who reads it, the planner who divides the work by it, and the person who accepts it. Executors are handed its decisions as well.

The full form was measured on `settings-grouped-by-source`, an intent of one sentence ("change settings… divide it into groups, make dropdowns for models, divide it by sources"). The author wrote 47 thousand characters in 26 sections. The planner was handed 104 thousand characters. Over half of the specification (Users, Stories, Goals, Context, Architecture, Technology, Alternatives, Dependencies, Assumptions, Risks, Observability, Rollout and Metrics, about 25 thousand characters) was read by no agent that built from it, only by the reviewer and the person. The design sections (Data model, Interfaces, Components) were then written a second time by the planner, as the names each unit provides. Every such detail is a place where two documents can disagree. The reviews found exactly those disagreements, and each one sent a document back to be written whole again.

The short form keeps what the work needs and nothing else. It says what changes and how it is judged. How the code does it is the plan's. The plan is written by a planner who reads the code, and it alone names the types, fields, functions and files.

## The short form

The author is told to write as little as leaves nothing to guess, one sentence per point, a page at most for a task said in a sentence. `document` holds only these keys:

| Key | What it holds | Who reads it |
|---|---|---|
| `summary` | Two to four sentences: what changes, for whom, and why | The person, the reviewer, the planner |
| `flows` | How a person uses it, one point per path: the ordinary one first, then each alternative that matters | The person, the reviewer, the planner |
| `requirements` | The functional requirements, FR-1, FR-2…, one testable statement each, as few as state the change whole | Everyone, the executors included |
| `edge_cases` | Only the cases this change makes possible, each with what happens | Everyone, the executors included |
| `non_goals` | Only what a reader would otherwise expect the change to do, often none | The person, the reviewer, the planner |
| `open_questions` | Only what the person who asked must decide | The person |

Around the document, unchanged in either form: the statement, the class, the route, the criteria (when, then, procedure), the scope, the new and existing tests, the termination and what comes later. A draft is refused when it has no summary, no flows or no requirements. The route is `short` for a small change — no new behaviour (never class C3 or C4), its criteria decided by the person or by the existing tests (code changed has one its existing tests judge), no new test, at most three files named one by one — which one agent then carries whole from a plan derived from the specification; otherwise `full` ([conventions.md](conventions.md), [rules.md](rules.md) R25). A short draft that is no small change is sent back saying so.

The reviewer of a short specification is told the design is the plan's, and never asks for it, for more detail, or for sections it leaves out.

## The full form

The full form is a product requirements document, a design document and a request for comments together, as the best engineering organisations write one. `document` holds every key below. A draft is refused when, besides the summary, flows and requirements, it has no interfaces or no components.

| Key | What it holds |
|---|---|
| `summary` | One paragraph: what changes, for whom, and why, readable alone |
| `context` | The problem and its motivation, and what exists now in the estate |
| `goals`, `non_goals` | What the change achieves, and what could reasonably have been a goal and deliberately is not |
| `users` | Who meets the change, and in what role |
| `user_stories` | "As a user, I want an action, so that an outcome" |
| `flows` | How a person uses it, step by step, for every path |
| `requirements` | The functional requirements, numbered FR-1, FR-2… |
| `non_functional` | Security, privacy, error handling, data integrity, limits, performance, accessibility, as far as they matter |
| `architecture` | The parts and how they talk to each other and to what exists |
| `data_model` | What is kept, its fields and types, where and for how long |
| `interfaces` | Every route, command or function another part calls, with signatures in the estate's language |
| `components` | Which file holds what |
| `technology` | Languages, libraries, protocols and services, and why |
| `edge_cases` | Wrong input, repetition, expiry, absence, refusal, concurrency, failure of what it depends on, each with what happens |
| `alternatives` | Designs weighed and why not chosen |
| `dependencies`, `assumptions` | What it relies on; what is taken as true without proof |
| `risks` | What could go wrong or be misread, and how it is contained |
| `observability` | What is logged or measured to see it work in use |
| `rollout` | How it is shipped, migrated, and undone |
| `test_strategy` | Which tests judge which criteria, at which entry point, with which fakes |
| `success_metrics` | How, once in use, it is known to have achieved its goals |
| `open_questions` | What the person who asked must decide |

The reviewer of a full specification also asks whether the design is concrete enough to build without guessing: the data kept, the interfaces with their methods, which file holds what, and what tests stand in for.

Executors are handed the same decisions in either form: the functional and non-functional requirements, the data model, the interfaces, the components, the edge cases, and, for a tests unit, the test strategy. They get those that are there. In the short form these are the requirements and edge cases, and the plan's units carry the names.

## Choosing the form

- **The person's setting.** In `models.json`, `"spec": "full"` has every task written in the full form. Leaving it out, or `"short"`, keeps the default.
- **The bench.** `iflow bench --set spec=full` (or `spec=short`) carries the reference tasks in that form, to set one against the other.
- **In code.** It is `flow.Config.FullSpec`, and the author's instructions are `intentSystem` and `intentSystemFull` in `internal/flow/intent.go`.

## What the bench measures

Each line the bench writes to `.estate/bench.jsonl` holds, under `docs`, what the task's specification and plan came to:

| Field | What it counts |
|---|---|
| `spec_chars`, `spec_words` | The specification as the person reads it, `change.md` |
| `spec_writes`, `plan_writes` | How often each document was written: the first time, after its review, and each attempt a check sent back |
| `spec_mends`, `plan_mends` | The writings after a review: what a review stopped. The aim is none in nine tasks of ten |
| `spec_blocking`, `plan_blocking` | The findings the reviews called blocking |
| `spec_findings`, `plan_findings` | Every finding the reviews made |
| `seconds_by_area` | The models' time in each area, 1 to 6 |

The terminal prints the same under each task. A form is better when it lands as often while its specification is shorter, written fewer times, and mended less.
