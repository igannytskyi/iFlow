# Planning and execution

## The idea

A change moves left to right, and each step only narrows what the one before it decided:

1. **Intent.** The person says what they want, loosely.
2. **Specification.** An author turns it into a specification: what the change is to do, the criteria by which it is judged, and the scope it may touch — a package's folder where its files are not known one by one. It says *what*, not *how*: a function or a file is named only where the task names it. To write it, the author is handed the project's present state and what the project is for: where the task's words land, how those names are declared, the project's own README and AGENTS.md, and the person's earlier decisions. A reviewer checks the specification, then the person accepts it.
3. **Plan.** A planner divides the specification into units. Every unit serves criteria the specification already states. A unit invents nothing: it carries out a decision or checks one.
4. **Execution.** Agents carry the units, each in its own copy of the estate.
5. **Assurance.** The result is judged against the criteria, by tests written before the code and by the person where only a person can see.
6. **Landing.** What holds lands, in the plan's order.

**What is strict, and what is a hint.** Strict is what the person decides — the specification's criteria and scope — and the evidence that they hold: the test ledger, the runner's report, the whole suite, the person's affirmation. The plan — the division into units, the files of each, the names they give each other — is made on the code, by a planner that reads it, and the agents follow it. An agent who finds it needs a file of the specification's scope its unit was not given is given it where that is safe; that is recorded and shown to the person, never a failure. A run stops only where the evidence shows the criteria cannot be met as stated.

The reason to divide at all is that **each agent's piece fits its effective context**. That is the part of the window a model actually uses well, and it is far smaller than the window itself. Within it, an agent writes less, but writes it well.

The evidence (November 2026) supports this:

- Quality falls with input length even when the model retrieves everything it needs. It falls well inside the window a model claims: by 14–85% in one study, and to half at 32K tokens for 10 of 12 models in another.
- Text that is near the subject but wrong, such as a neighbouring file, does more harm than length alone.
- Narrowing what a code agent sees raises what it resolves.

The known cost of dividing is that agents decide the same thing differently. So **the shared decisions travel whole to every unit**: the specification's decisions and the contract of names and signatures. Only the code each agent is handed is cut down to what its unit needs.

## The plan

The plan has three kinds of unit:

- **contract**: declares every name the units give each other, without behaviour. The framework writes it from the plan's provisions — file, name, kind, the type a field or method belongs to, its declaration — each language by its own declarer (Go, Python, JavaScript); a function or method fails as not yet done when called. Only where a file's language has no declarer is it handed to an agent;
- **tests**: tests written first, which fail before the change;
- **code**: the code itself.

```
contract ──► tests ──► code (chain A) ─┐
                       code (chain B) ─┼──► the last code unit
                       code (chain C) ─┘
```

Code units that change a file in common form a chain and are carried in order. A code unit also waits for every earlier one whose files it reads or whose names it calls: the contract declares a name, but only the unit that writes it gives it the behaviour the later unit's tests ask for. A criterion is judged at the code unit that serves it last — or later, at the last that wires it: a unit that builds on what a server of the criterion provides, in the folder of a test that judges it. A test reaches the code of its own folder first, its package, and the wiring there of what the earlier unit made is what the test passes through. Once the tests are written, what they call is read from them, through the helpers of their file; a later unit that gives a name they call moves the judging to it, since before it the name is the contract's stub. That unit waits for every other that serves the criterion, and its check is the build and then the criterion's tests, as the test ledger names them; a unit before it is held to the build. Units that wait for nothing of each other are carried at the same time; that is the only source of parallel work, and it is computed from the plan, not chosen. The last code unit completes the change: it must pass the change's tests and then the tests of every package the change touches, where its language has packages (the whole suite where not); the whole suite runs once, in assurance, and what it finds comes back to be mended. Before a run spends anything, every model and executor it is carried with is asked whether it can be used — its program installed, its key taken, credit left — and a run that could not be carried stops there, the environment's to mend.

A change on the short route ([conventions.md](conventions.md), R25) has no planner: its plan is derived from the specification — one code unit, its scope the specification's, serving every criterion — and is written, with a review saying it was derived and why nothing was left to review, as any plan is. Its one agent is handed the specification's decisions as every unit's is, and assurance judges what it made as it judges anything.

A full-route change whose specification names new tests, and whose scope and new tests together fit one agent (`Flow.OneLines`, by default 6000 lines), is carried the same way unless the run asks for units: its plan is derived as one `change` unit, which writes the criteria's tests first and then the code, until they pass. Its tests must fail on the estate without its code — tests that pass there judge nothing and are refused at once. Independence moves to assurance: a reviewer who wrote neither the tests nor the code holds the tests to the criteria; tests it finds sound make the evidence `by-executor`, otherwise `not-independent`, which supports no `met` (R3), and its findings go back to the same agent to mend, as a refusal of the tests' reviewer.

A plan whose code units must write outside the specification's scope does not go back to its planner: the planner read the code and found what the change touches, and only the specification may widen what the person accepted. The specification goes back to its author, told which files and why, and then to the person, once a run. What the method decides and no model need is mended by the framework before the rules are held, and said: a unit that writes nothing is taken out and what it served the last code unit serves; tests units writing the same test file are one; a tests unit keeps only the criteria the new tests judge; a criterion no code unit serves is served by the last code unit, which completes the change. A plan that still breaks any of the rules below goes back to its planner, told which and why: the plan is what the agents follow, and the planner, which reads the code before it plans, mends it there rather than hand the agents a fault. P1–P12 are one function of the plan and the specification, `meta.PlanBreaches`, and the gate holds every plan to it as rule R24; P7, P10's estate half and P11 depend on the estate as it stood and are held at planning. Only P13, a unit's weight, is a hint: what does not fit an agent's budget is handed by its outline and read by parts. The planner gets at most three tries. If no plan holds, area 2 stops and says why; nothing is made up in the planner's place.

| | Rule | Checked |
|---|---|---|
| P1 | Contract first, then tests units, then at least one code unit | R24 |
| P2 | Every unit has a kind, a scope, an objective and tasks | R24 |
| P3 | A unit writes only what the specification lets its kind write | R24 |
| P4 | Every new test file is written by exactly one tests unit | R24 |
| P5 | Every criterion is served by a code unit; every unit serves one; a tests unit only what the new tests judge | R24 |
| P6 | Every name provided has a file in scope, a kind and a signature | R24 |
| P7 | No unit provides a name its package already declares | `providedAlready`, at planning |
| P8 | No name is provided twice in one package | R24 |
| P9 | A contract exists whenever tests and code are written apart | R24 |
| P10 | A unit uses only names the estate defines or an earlier unit provides | R24; against the estate: `orderOf` |
| P11 | A unit reads only files that exist or another unit writes | at planning, against the estate: `unitsOf` |
| P12 | No unit's scope holds what judges the change | R24 |
| P13 | A unit fits one agent: its brief, the specification's decisions and the files it changes whole, within the budget | a hint: what does not fit is handed by its outline and read by parts |

## Carrying a unit

A unit is carried in a copy of the estate holding exactly the candidates of the units it waits for, and no others. What its agent is handed, and what it asks of the estate as it works, comes from that copy.

Every file the agent writes is judged at once, so that it sees a mistake one step after it makes it: by the language's server, where one is installed (gopls, pyright, typescript-language-server, rust-analyzer), which says in a moment what an editor would underline; by the language's own fast build where none is, or where the server cannot be asked. Neither is the unit's check, which judges it when it says it is done.

What comes of each carrying is one outcome, and the outcome decides what happens next:

| Outcome | What follows |
|---|---|
| candidate | kept; the units waiting on it may go |
| holds — the tests pass before any code | the change is closed: nothing to do |
| contract acts — the tests pass only with the contract | contract and tests carried again, once; it cannot happen where the framework declares the contract |
| the contract cannot be declared as the plan states it | the plan goes back to its planner, with why, once |
| tests wrong — a code unit blames a test file | its first claim goes to an arbiter who wrote neither, who holds it against the criteria the tests judge: where the tests stand, the code unit is carried again, told so and what they ask of it, and the tests are not touched; where they are wrong, that tests unit is carried again to mend what the arbiter found, and the blaming unit after it, once; wrong again, the specification goes back to its author with why, once, and the person accepts it again |
| tests leave files — what a unit changed outside its scope is files new to the estate that its check, run again in its copy, writes again | its tests' doing, not its edits: the unit is carried again, told which files its tests wrote where they run and to make them under their own temporary folder, once; left again, it fails |
| a file beyond the unit — the agent writes a file of the specification's scope its unit was not given | given it, where nothing judges it and no unit carried apart from it writes it; recorded in the execution (`widened`) and shown to the person; refused otherwise, with why |
| cannot — the unit cannot be done as planned | the plan goes back to its planner, once; where what must change is a file outside the specification's scope, the specification goes back to its author, once |
| failed | area 4 stops and says why; the change can be resumed |

Every reason to carry a unit again has a bound, so area 4 always ends. Where a bound is reached because what a unit was built from is at fault, the change goes back to the step that decided it — the specification or the plan — handed what it decided and why a later step could not build on it, once a run for each; it is not mended where it failed.

## What each agent is handed

Everything below fits one budget: 16000 tokens unless the settings' `tuning.flow.pack_tokens` says otherwise.

| | Author | Planner | Contract | Tests | Code |
|---|---|---|---|---|---|
| the intent | ✓ | ✓ | ✓ | ✓ | ✓ |
| the project's own words (README, AGENTS.md), earlier decisions | ✓ | | | | |
| the estate's map, by names | ✓ | ✓ | | | |
| the specification, whole | | ✓ | | | |
| its decisions and the unit's criteria | | | ✓ | ✓ | ✓ |
| the contract | | | ✓ | ✓ | ✓ |
| its files and what it reads, whole | | | ✓ | ✓ | ✓ |
| the tests it must pass, whole, by the test ledger | | | | | ✓ |
| what earlier units wrote, by path | | | | ✓ | ✓ |
| around them: signatures and names only | | | ✓ | ✓ | ✓ |

A tests unit is handed the code its tests exercise as declared, the tests already beside its files by outline, and one of them whole: the test there that builds most on the helpers those tests declare. That is how a test in the folder sets up the state it judges, which an outline does not say; a test sets its state up the same way, and never drives the whole program — a fake model answering the program's own prompts, a service started to reach a screen — where a helper sets the state directly. The planner is shown the same example.

A tests unit answers, besides its tests, with its part of the **test ledger**: each test it wrote, its file, and the criterion it judges. Its check holds the ledger to what it wrote; the ledger is kept in the execution document, and every later step that needs to know which test judges what reads it there (below, *What passes between the steps*).

The author and the planner decide on the code, not on a guess at it: each is an agent that reads only (`harness.Study`). It is handed the estate's map and, for Go, an outline of the files the change works in — every type with its fields or methods, every function with what it calls — and asks the estate's graph where things are and what calls what, then reads the files its decision needs, before it answers with the specification or the plan. A model that holds no conversation is asked once, with what it is handed.

What else it needs, the agent reads with its tools: files by parts, where a name is defined, who uses it.

The budget is spent in this order:

1. its goal;
2. the tests it must pass;
3. the files it changes, whole, unless one alone is longer than the whole budget;
4. what it reads, reduced to an outline as soon as it would crowd out the rest;
5. signatures and names.

The tokens each agent was handed are recorded with its costs.

## What passes between the steps

Every step hands the next what it needs as data, written by the step that knows it and checked as it is written; no step reads another's text to find out what it did. Dividing the work is sound only so: a single agent recovers what it needs by reading its own context, and divided agents cannot.

| From → to | What passes | Form |
|---|---|---|
| person → author | the intent | the person's words |
| estate → author, planner | the map of names; for Go, an outline of the files the change works in — types with their fields and methods, functions with what they call; the graph to ask, and the files to read | data from the estate |
| author → plan | criteria (id, when, then, judged by new tests or by the person), scope, new test files, existing tests | typed JSON, checked by the gate |
| plan → units | each unit's kind, scope, criteria (chosen among the specification's ids), what it provides, uses and reads | typed JSON, R24 |
| plan → scheduler | which unit waits for which | derived: shared files, reads, uses, a criterion's last server |
| tests unit → every later step | which tests it wrote, and which criterion each judges | the **test ledger**, held to what was written |
| code unit ← its check | whether the criteria it serves last hold | the build, then those criteria's tests |
| test run → framework | which tests passed, failed, did not run, did not build | the runner's report for machines (`go test -json`, JUnit XML); a runner with none is judged as a whole |
| agent → framework | the unit cannot be done; which tests are wrong; which files outside its scope | tests by name, files by path, each checked when said, mapped through the ledger |
| candidates → assurance | each criterion met or not | each criterion by its own tests, as the ledger names them |

```
criterion ──(specification)──► judged by new tests in file F
    │
    ▼ (plan)
tests unit writes F for its criteria          code units serve criteria
    │
    ▼ (its answer, checked by the framework)
ledger: test · file · criterion · unit
    ├──► the code unit that serves a criterion last: must pass its tests
    ├──► a failing test: its criterion and its unit, exactly
    └──► assurance: each criterion by its own tests
```

## Open

1. Outcomes for blaming the contract or an earlier code unit, each with its bound.
2. A test that drives the scheduler through random outcomes and shows that it always ends.
3. Tools' machine-readable reports in place of patterns over their output.
4. A bench task on an estate large enough for the budget to matter. Today's bench hands 2–5k tokens a unit, so it cannot show the budget's effect.
