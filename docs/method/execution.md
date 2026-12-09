# Planning and execution

## The idea

A change moves left to right, and each step only narrows what the one before it decided:

1. **Intent.** The person says what they want, loosely.
2. **Specification.** An author turns it into a specification: what the change is to do, the criteria by which it is judged, and the scope it may touch — a package's folder where its files are not known one by one. It says *what*, not *how*: a function or a file is named only where the task names it. To write it, the author is handed the project's present state and what the project is for: where the task's words land, how those names are declared, the project's own README and AGENTS.md, and the person's earlier decisions. A reviewer checks the specification, then the person accepts it.
3. **Plan.** A planner divides the specification into units. Every unit serves criteria the specification already states. A unit invents nothing: it carries out a decision or checks one.
4. **Execution.** Agents carry the units, each in its own copy of the estate.
5. **Assurance.** The result is judged against the criteria, by the change's tests — which failed on the estate before it — and by the person where only a person can see.
6. **Landing.** What holds lands, in the plan's order.

**What is strict, and what is a hint.** Strict is what the person decides — the specification's criteria and scope — and the evidence that they hold: the test ledger, the runner's report, the whole suite, the person's affirmation. The plan — the division into units and the files of each — is made on the code, by a planner that reads it, and the agents follow it. An agent who finds it needs a file of the specification's scope its unit was not given is given it where that is safe; that is recorded and shown to the person, never a failure. A run stops only where the evidence shows the criteria cannot be met as stated.

The reason to divide at all is that **each agent's piece fits its effective context**. That is the part of the window a model actually uses well, and it is far smaller than the window itself. Within it, an agent writes less, but writes it well.

The evidence (November 2026) supports this:

- Quality falls with input length even when the model retrieves everything it needs. It falls well inside the window a model claims: by 14–85% in one study, and to half at 32K tokens for 10 of 12 models in another.
- Text that is near the subject but wrong, such as a neighbouring file, does more harm than length alone.
- Narrowing what a code agent sees raises what it resolves.

The known cost of dividing is that agents decide the same thing differently. So **the shared decisions travel whole to every unit**: the specification's decisions, its interfaces among them. Only the code each agent is handed is cut down to what its unit needs.

## The plan

Every unit writes the tests of the criteria it serves and the code that passes them: one agent, its tests and its code together. Its tests must fail on the estate as it stood without its code — tests that pass there judge nothing and are refused at once. The tests are held where they are written, before the code: the agent writes them and their ledger first and says so (`tests_written`), and the framework then runs them on the estate as it stood and has a reviewer who wrote neither the tests nor the code hold each to its criterion, by a rule the agent was told before it wrote them — judge the outcome the criterion states, never a field, a type or the code's words. What the reviewer finds goes to the agent at once, to mend in the same run; the agent is not done until its tests stand. Tests it finds sound make the evidence `by-executor`, otherwise `not-independent`, which supports no `met` (R3). Assurance takes the tests as they were held while they are unchanged; an agent that cannot be asked as it works, or tests changed after they were held, are reviewed in assurance as before, and its findings go back to the same agent to mend, as a refusal of the tests' reviewer.

Units are carried in the plan's order where they build on each other: a unit waits for every earlier unit that writes a file it writes or reads. Units that wait for nothing of each other are carried at the same time; that is the only source of parallel work, and it is computed from the plan, not chosen. A unit whose scope holds no new test file writes no tests: the tests of the units before it judge what it serves. The last unit completes the change: it waits for every other, and must pass the change's tests and then the tests of every package the change touches, where its language has packages (the whole suite where not); the whole suite runs once, in assurance, and what it finds comes back to be mended. Before a run spends anything, every model and executor it is carried with is asked whether it can be used — its program installed, its key taken, credit left — and a run that could not be carried stops there, the environment's to mend.

A change on the short route ([conventions.md](conventions.md), R25) has no planner: its plan is derived from the specification — one unit, its scope the specification's, serving every criterion — and is written, with a review saying it was derived and why nothing was left to review, as any plan is. Its one agent is handed the specification's decisions as every unit's is, and assurance judges what it made as it judges anything.

A full-route change whose specification names new tests, and whose scope and new tests together fit one agent (`Flow.OneLines`, by default 6000 lines), is carried the same way unless the run asks for units: its plan is derived as one unit.

A plan whose units must write outside the specification's scope does not go back to its planner: the planner read the code and found what the change touches, and only the specification may widen what the person accepted. The specification goes back to its author, told which files and why, and then to the person, once a run. What the method decides and no model need is mended by the framework before the rules are held, and said: a unit that writes nothing is taken out and what it served the last unit serves; a criterion no unit serves is served by the last unit, which completes the change. A plan that still breaks any of the rules below goes back to its planner, told which and why: the plan is what the agents follow, and the planner, which reads the code before it plans, mends it there rather than hand the agents a fault. The rules held by R24 are one function of the plan and the specification, `meta.PlanBreaches`; P11 depends on the estate as it stood and is held at planning. Only P13, a unit's weight, is a hint: what does not fit an agent's budget is handed by its outline and read by parts. The planner gets at most three tries. If no plan holds, area 2 stops and says why; nothing is made up in the planner's place.

| | Rule | Checked |
|---|---|---|
| P1 | A plan has a unit | R24 |
| P2 | Every unit has a scope and a brief | R24 |
| P3 | A unit writes only the specification's scope and its new test files | R24 |
| P4 | Every new test file is written by exactly one unit | R24 |
| P5 | Every criterion is served by a unit; every unit serves one | R24 |
| P11 | A unit reads only files that exist or an earlier unit writes | at planning, against the estate: `unitsOf` |
| P12 | No unit's scope holds what judges the change, but its new tests | R24 |
| P13 | A unit fits one agent: its brief, the specification's decisions and the files it changes whole, within the budget | a hint: what does not fit is handed by its outline and read by parts |

P6–P10 held the contract between units written apart — tests by one agent, code by another — and went with it in plan version 3: measured on the bench and on the server, the contract and the disputes it bred stopped more changes than anything else.

## Carrying a unit

A unit is carried in a copy of the estate holding exactly the candidates of the units it waits for, and no others. What its agent is handed, and what it asks of the estate as it works, comes from that copy.

Every file the agent writes is judged at once, so that it sees a mistake one step after it makes it: by the language's server, where one is installed (gopls, pyright, typescript-language-server, rust-analyzer), which says in a moment what an editor would underline; by the language's own fast build where none is, or where the server cannot be asked. Neither is the unit's check, which judges it when it says it is done.

What comes of each carrying is one outcome, and the outcome decides what happens next:

| Outcome | What follows |
|---|---|
| candidate | kept; the units waiting on it may go |
| holds — the unit's tests pass on the estate as it stood | the change is closed: nothing to do |
| tests leave files — what a unit changed outside its scope is files new to the estate that its check, run again in its copy, writes again | its tests' doing, not its edits: the unit is carried again, told which files its tests wrote where they run and to make them under their own temporary folder, once; left again, it fails |
| a file beyond the unit — the agent writes a file of the specification's scope its unit was not given | given it, where nothing judges it and no unit carried apart from it writes it; recorded in the execution (`widened`) and shown to the person; refused otherwise, with why |
| cannot — the unit cannot be done as planned | the plan goes back to its planner, once; where what must change is a file outside the specification's scope, the specification goes back to its author, once |
| failed | area 4 stops and says why; the change can be resumed |

Every reason to carry a unit again has a bound, so area 4 always ends. Where a bound is reached because what a unit was built from is at fault, the change goes back to the step that decided it — the specification or the plan — handed what it decided and why a later step could not build on it, once a run for each; it is not mended where it failed.

## What each agent is handed

Everything below fits one budget: 16000 tokens unless the settings' `tuning.flow.pack_tokens` says otherwise.

| | Author | Planner | Unit |
|---|---|---|---|
| the intent | ✓ | ✓ | ✓ |
| the project's own words (README, AGENTS.md), earlier decisions | ✓ | | |
| the estate's map, by names | ✓ | ✓ | |
| the specification, whole | | ✓ | |
| its decisions and the unit's criteria | | | ✓ |
| its files and what it reads, whole | | | ✓ |
| the tests beside its new tests, by outline, and one whole | | | ✓ |
| what earlier units wrote, by path | | | ✓ |
| around them: signatures and names only | | | ✓ |

A unit is handed the tests already beside its new test files by outline, and one of them whole: the test there that builds most on the helpers those tests declare. That is how a test in the folder sets up the state it judges, which an outline does not say; a test sets its state up the same way, and never drives the whole program — a fake model answering the program's own prompts, a service started to reach a screen — where a helper sets the state directly. The planner is shown the same example.

A unit answers, besides its tests and code, with its part of the **test ledger**: each test it wrote, its file, and the criterion it judges. Its check holds the ledger to what it wrote; the ledger is kept in the execution document, and every later step that needs to know which test judges what reads it there (below, *What passes between the steps*). A test of the ledger that another unit wrote is not taken out: a write that would is undone and refused.

The author and the planner decide on the code, not on a guess at it: each is an agent that reads only (`harness.Study`). It is handed the estate's map and, for Go, an outline of the files the change works in — every type with its fields or methods, every function with what it calls — and asks the estate's graph where things are and what calls what, then reads the files its decision needs, before it answers with the specification or the plan. A model that holds no conversation is asked once, with what it is handed.

What else it needs, the agent reads with its tools: files by parts, where a name is defined, who uses it.

The budget is spent in this order:

1. its goal;
2. the files it changes, whole, unless one alone is longer than the whole budget;
3. what it reads, reduced to an outline as soon as it would crowd out the rest;
4. signatures and names.

The tokens each agent was handed are recorded with its costs.

## What passes between the steps

Every step hands the next what it needs as data, written by the step that knows it and checked as it is written; no step reads another's text to find out what it did. Dividing the work is sound only so: a single agent recovers what it needs by reading its own context, and divided agents cannot.

| From → to | What passes | Form |
|---|---|---|
| person → author | the intent | the person's words |
| estate → author, planner | the map of names; for Go, an outline of the files the change works in — types with their fields and methods, functions with what they call; the graph to ask, and the files to read | data from the estate |
| author → plan | criteria (id, when, then, judged by new tests or by the person), scope, new test files, existing tests | typed JSON, checked by the gate |
| plan → units | each unit's scope, criteria (chosen among the specification's ids) and what it reads | typed JSON, R24 |
| plan → scheduler | which unit waits for which | derived: shared files, reads, the plan's order |
| unit → every later step | which tests it wrote, and which criterion each judges | the **test ledger**, held to what was written |
| unit ← its check | whether its tests and those of the units before it that judge its criteria pass | the build, then those tests, as the ledger names them |
| test run → framework | which tests passed, failed, did not run, did not build | the runner's report for machines (`go test -json`, JUnit XML); a runner with none is judged as a whole |
| agent → framework | the unit cannot be done; which files outside its scope | tests by name, files by path, each checked when said, mapped through the ledger |
| candidates → assurance | each criterion met or not | each criterion by its own tests, as the ledger names them |

```
criterion ──(specification)──► judged by new tests in file F
    │
    ▼ (plan)
a unit writes F for its criteria, and the code that passes it
    │
    ▼ (its answer, checked by the framework)
ledger: test · file · criterion · unit
    ├──► a later unit serving the criterion: must pass its tests
    ├──► a failing test: its criterion and its unit, exactly
    └──► assurance: each criterion by its own tests
```

## Open

1. A test that drives the scheduler through random outcomes and shows that it always ends.
2. Tools' machine-readable reports in place of patterns over their output.
3. A bench task on an estate large enough for the budget to matter. Today's bench hands 2–5k tokens a unit, so it cannot show the budget's effect.
