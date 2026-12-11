# How the framework's code is written

The rules the Go of this repository is held to: where a package goes, what it may import, what it is called, how it reports a failure, how it is tested. They are the Go project's own guidance — [Organizing a Go module](https://go.dev/doc/modules/layout), [Go Code Review Comments](https://go.dev/wiki/CodeReviewComments), [Go Test Comments](https://go.dev/wiki/TestComments), [Package names](https://go.dev/blog/package-names) — and [Google's Go style](https://google.github.io/styleguide/go/), applied here; where this file is silent, they decide. What is checked mechanically says by what; the rest is for review.

## What a clean framework is

![Logic, framework, tooling and configuration, each apart](images/structure.svg)

The rules below come before everything else in this file; every later section applies them. They are drawn from the Go project's own guidance above, and from what the practice of building frameworks has settled:
- the separation of policy and mechanism ([Wikipedia](https://en.wikipedia.org/wiki/Separation_of_mechanism_and_policy));
- ports and adapters ([Cockburn](https://alistair.cockburn.us/hexagonal-architecture/));
- a functional core in an imperative shell ([Bernhardt](https://www.destroyallsoftware.com/screencasts/catalog/functional-core-imperative-shell));
- parsing at the boundary ([King](https://lexi-lambda.github.io/blog/2019/11/05/parse-don-t-validate/)), and making illegal states unrepresentable ([Minsky](https://blog.janestreet.com/effective-ml-revisited/));
- typed models over untyped maps, as Terraform's plugin framework learned ([HashiCorp](https://developer.hashicorp.com/terraform/plugin));
- configuration kept apart from code and checked strictly as it is read ([JetBrains](https://blog.jetbrains.com/idea/2026/08/spring-boot-configuration-management-best-practices/)).

A change that breaks a rule is not made, however small. A rule found wrong is changed here first, never quietly broken.

### Four parts, never mixed

1. **The logic is the method, and nothing else.** The method's documents (`docs/method/`), its data model (`method/meta`), its rules (`method/gate`) and what a change owes (`method/ledger`) say what is decided and when. They are policy. They know no model, and no language or tool an estate is written or run with; the gate runs only the framework's own tests, which judge the framework itself (R12, R22).
2. **The framework carries the logic.** It is `flow`, `agent/harness`, `service` and the screens. It is mechanism: it runs the areas in order, holds the agents to their bounds, runs commands and keeps the record. It decides nothing the method does not, and adds no rule of its own.
3. **The tooling is plug-ins, and where they run.** These are `language`, `tooling` and `estate/reader`, with `sandbox` and `machine`, where every command runs. Everything particular to one language, runner, tool or format lives here, as one value of a type the framework declares. The framework names none of them: the packages listed below as the core may not hold a language's or a tool's name, mark or extension, and `test/architecture` fails the build on one.
4. **The configuration is files.** It lives in `config/`. What the framework is set to is kept there, never in code. That means the defaults of every bound (`tuning.json`), the models a first start chooses and those offered for picking (`models.json`, `catalogue.json`), and the languages known (`languages.json`), and how the framework's own mechanism is paced — its polls, its waits, its graces (`timing.json`).

Configuration depends on nothing. The logic reads only its own documents. The tooling knows nothing of the logic or the framework. The framework depends on the logic and on the types the tooling declares, never the other way round. The logic changes when the method does, the framework when how work is carried does, a plug-in when a tool does, and a file when a value does. None of them changes because another did.

### The framework and its plug-ins

5. **A plug-in is a value, listed by hand.** A language is a `language.Language`, built from its entry in `config/languages.json`. Where data cannot say something — packages found by reading the estate, a report's format — the language's own code adds it, in one file of `internal/language`. Plug-ins are listed explicitly in their package, never registered by `init`, so the whole set is read in one place. Adding a language is one entry in the file, and code only for what the entry cannot say.
6. **The framework asks a plug-in and reads its typed answer.** It gets commands as `[]string`, reports as `testrun.Report`, files as names and contents. It never compares a plug-in's name (`if l.Name == "go test"`) and never reads what a plug-in's program said. The plug-in parses that, once.
7. **The contract between framework and plug-in is typed, and the framework enforces it.** A plug-in cannot reach past its type into the framework's state, and what it answers is checked where it enters. A document's shape is versioned (`schema`), and an older version is read by one upgrade function.
8. **Effects at the edge, decisions in the middle.** What decides — the order units run in, whose a failure is, a rule, a verdict — is a pure function of typed values. It does no I/O, and reads no clock, no environment and no randomness, so it is tested by a table of cases and replayed exactly. What acts stays at the edge and hands its results in as values. Acting means running a command (only through `sandbox.Run`), files, the network, a model, or the clock.

### Data, not prose

9. **Everything that crosses between parts, areas, units and agents is typed data.** A role, a dependency, an outcome or a test's result is a field with a type, a schema and a validation. It is never a convention in prose, a prefix in a title, a marker in a prompt, or a regular expression over what an agent or a runner wrote.
10. **Parse at the boundary, once.** Text from outside — a model's answer, a runner's report, a file, a setting — becomes a type where it enters, and past that point only the type is read. A runner that writes no report for machines is judged by whether it passed as a whole.
11. **Illegal states cannot be built.** A set of codes is a type with its values, not a free string. Absence is a pointer or a field marked so, not a sentinel. A value that holds only when two fields agree is one field, or is built by one constructor that checks it. Typed structures, not `map[string]any`, past the boundary.

### Algorithms

12. **Every algorithm is a known, general one, with its invariant said.** For example:
    - an order of units is a topological order of what builds on what;
    - what a change broke is the difference of two sets of typed results;
    - a command template is filled by substitution, not by code per language.

    The comment states what holds before and after. The cost is in proportion to the input; where it is not, the comment says why it is bounded.
13. **Deterministic and total.** The same input gives the same output: a map whose order reaches the output is ranged sorted, and randomness is seeded and recorded. Every input of the function's type is answered; a case that cannot happen returns an error saying so, and is never guessed past.
14. **A judgement is said to be one, and measured.** Where no algorithm decides — how a long output is condensed, how much an agent is handed — the choice is one named function with its reason. Its numbers are configuration, and it is held on the bench (`iflow bench`), never tuned to one run.

### Configuration

15. **A value that is chosen is configuration; a value that is defined is code.** What the method or a format defines stays a constant beside its type, or in `docs/method/conventions.md`: a code, a version, a file's name, a protocol's endpoint. Everything chosen is in `config/`, each with its reason in the file's `why`: a bound, a time, a count, a model, a host, a price, a command, a pattern. No literal chosen by eye is in code.
16. **Configuration is read strictly, at one place, and checked at build.** `config.Read` refuses a key the type does not have, a reason that names no value, and a second value. It is read by the one package whose type it fills. A file built into the program that does not read fails the tests, never a run. The person's settings lie over the defaults field by field, a zero field meaning the default. The service turns settings into what a run is carried out with, and no package below it reads the environment or a settings file for itself. The sandbox's reading of what tools keep is the one edge where the person's machine is met.

### No patches

17. **A fix is at the cause, general, and proven general.** A failure is fixed where it arises, by the model being made able to say what was meant. Its test states the general behaviour, not the instance that was seen. A fix that recognises one wording, one language, one task, one model or one incident is refused. Where the general fix is larger than the task, it is recorded in `docs/backlog.md` and no patch is made.
18. **One place for each decision.** A second copy of a rule — in code, a prompt, a configuration or a document — is a defect, because two copies drift apart.
19. **What has no reason left goes.** When a model changes, the old way is deleted, not kept beside the new one. Code nothing calls, a field nothing reads, and a flag kept "for now" are removed in the change that made them so.
20. **A comment states the invariant and its reason, not the incident.** Dates, runs, servers and "seen on" stories belong in the git history and the backlog, not in code.

### Shape

21. **Small packages, small interfaces, explicit dependencies.** A package is one idea, and an interface is declared where it is used and holds only what is used. Dependencies are passed in as fields or parameters, never reached through a mutable package variable. A package variable is fixed once it is made: a table, a compiled pattern, a `sync.OnceValue` of configuration.
22. **Checked by machine where it can be.** `mise run test` runs these as tests: the order of imports, every test file named after the file it tests, the rules of names, the core naming no language or tool, configuration read strictly, no amount of time written into code (`TestNoAmountOfTimeIsWrittenInCode`), no comment telling an incident by its date (`TestNoCommentTellsAnIncidentByItsDate`), `gofmt`, `go vet`, and the race detector. A rule here that a machine could check and does not is owed a check, recorded in `docs/backlog.md`.

## Layout

```
iflow.go              package iflow: embeds what the program reads of docs/
config/               what the framework is set to, as files: tuning, timing, models, catalogue, languages
cmd/iflow/            the program: starts the commands or the window, nothing more
cmd/iflow-icon/       draws the icon
test/                 tests of the whole, one directory a kind: none tests one file
  architecture/       the rules of this file over the tree: levels, names, the core, time, comments
  deploy/             the deploy task, run in a sandbox
docs/                 everything written
internal/
  method/             the method as data: its areas, rules and classes
    meta/             the data model of a change: one type per document
    artifact/         reading and writing the documents a change is carried in
    ledger/           what the method still owes itself
    gate/             the mechanical check over one change
    adopt/            work specified in another method, read as intent
  estate/             what is known of the system a change is carried against
    reader/           what a file defines, refers to and imports, in any language
    measure/          the present way of working, measured on an estate
  agent/              who does the work, and with what model
    llm/              one question to a language model, and what it cost
    harness/          one unit carried out by an agent in a copy of the estate
    chat/             a conversation with a model beside the work
    models/           which model does each piece of work: the person's settings
  flow/               one task carried through the areas, area by area
  service/            holds every run for every screen that asks
    protocol/         how a screen speaks to the service
  screen/             the clients of the service
    cli/              the program's commands
    ui/               the window
    tui/              the terminal
    workspace/        what a viewer needs to know about a set of changes
    home/  icon/  notify/
  sandbox/            the environment a project's own commands run in
  machine/            the machine shared between the heavy commands runs carry: how many suites at once
  testrun/            a test runner's report, read
  textdiff/           a unified diff of two texts
  atomicfile/         a file written so that no reader sees half of it
  github/             a project's repository on GitHub: a private one cloned, a landed change offered as a pull request
  worktree/           the git worktree an intent is worked in: on its own branch, outside the repository, kept while it holds work
  keychain/           secrets kept in the macOS keychain: a provider's key, a remote service's token
  fswatch/            when something under a directory moved, from the system's notifications
  markdown/           the blocks of the Markdown the method's documents are written in
  lsp/                what a language server finds wrong with a file, as an editor underlines it
  tuning/             every bound a person may tune: how far an agent reads, how long it waits
```

- Programs are in `cmd/<name>/` and hold no more than starting the program; everything else is in `internal/`, so that nothing outside this module can come to depend on it. There is no `pkg/`.
- A directory groups packages of one area. It is a path, not a layer: a package's import path says where it belongs, its name what it gives.
- A package is one idea that can be named. Something conceptually distinct gets its own small package; two packages that a caller can only use together are one.
- A file is one part of its package, named for what it holds. Neither a file of thousands of lines nor a scatter of tiny files; there is no rule of one type to a file.
- Data a test reads lives in `testdata/` beside it, which the go tool ignores.

## Which way a package may import

Imports run downward only, in this order. The table is read by [`test/architecture`](../test/architecture/levels_test.go), which fails the build on a package the table does not place and on any import that runs upward:

| Level | Packages | What it knows |
|---|---|---|
| 0 configuration | `config` | What the framework is set to, as files apart from its code |
| 1 bounds | `tuning` | What a person may tune, as data |
| 2 tools | `iflow` `atomicfile` `console` `keychain` `fswatch` `lsp` `markdown` `machine` `tooling` `testrun` `textdiff` `github` `worktree` `estate/reader` `agent/llm` `method/meta` `method/adopt` `screen/icon` `screen/notify` | Nothing of the method |
| 3 documents and running | `method/artifact` `service/protocol` `sandbox` | The documents of a change, the messages of a screen; where a project's command runs |
| 4 what is known | `method` `method/ledger` `estate` `language` `agent/harness` `agent/models` `screen/home` | The method as data, the system and the languages it is written in, who works in it, the person's settings and projects |
| 5 judgement | `method/gate` `estate/measure` | What a change's evidence decides |
| 6 carrying | `flow` `agent/chat` `screen/workspace` | One task through the areas |
| 7 the service | `service` | Every run, for every screen; where settings become what a run is carried out with |
| 8 screens | `screen/ui` `screen/tui` `screen/rex` | What a person sees |
| 9 commands | `screen/cli` | What a person types |
| 10 programs | `cmd/iflow` `cmd/iflow-icon` | Starting it |
| 11 tests of the whole | `test/architecture` `test/deploy` | The program and its tree, checked whole |

- The core is `flow` `agent/harness` `method` `method/meta` `method/artifact` `method/ledger` `service/protocol`: the method, carried. Not one string in it names a language, a tool or a file that marks one — every name, mark, extension and program that `language` and `tooling` know — as [`test/architecture`](../test/architecture/levels_test.go) checks. The gate is left out of it because it judges the framework's own Go (R12, R22), not an estate's.
- The program built without the window (`-tags nowindow`), as the server builds it, holds nothing of it: what a command shows it says through its own words or the protocol's, never by importing `screen/ui`, as `test/architecture` checks.
- A package imports only from levels below its own. Two packages on one level do not import each other; when one must, it belongs a level up.
- A screen — the window, the terminal — shows what the service holds and asks the service to act. It reads the method's data — documents, the workspace, the messages of the protocol — and never imports what carries or judges the work — `flow`, `agent/harness`, `agent/chat`, `method/gate`, `estate`, as `test/architecture` names them. Whatever a screen needs of them is a method of the protocol.
- Nothing outside `screen/` and `cmd/` imports a package under `screen/`: the service knows no screen.
- No bound is written into the code that uses it. A number or a time a person may want otherwise — how much an agent is handed, how long it may go without progress, how often a request is sent again, how long a screen waits — is a field of `tuning`, its default and the reason for it in `config/tuning.json`, read from the person's settings and handed to whoever is held to it; a zero field is the default. What stays a constant is what is defined rather than chosen: a file's name, a format's or a protocol's version, a system's code, an exit status, the width of a drawn line. The shape of an algorithm — how a long output is condensed, how a file's change time is trusted — is a constant only when it is named once, with its reason, beside the one function that uses it (rule 14).
- Settings are data. Turning them into what a run is carried out with — models, executors, a tape to replay — is done once, in the service, which is the only package that knows both.
- An interface is declared where it is used, not beside what implements it, and only once something uses it. An interface brought in to break an import cycle means the packages are drawn wrong.

## Names

A name is read far more often than it is written: it says what the thing is, in one style everywhere, so that a reader who knows one corner knows them all. English, British spelling (`catalogue`, `colour`), except a name another system gives (`color.NRGBA`, `http.StatusOK`).

- **A package** is named for what it gives, one short lower-case word, read at the call: `llm.Usage`, `textdiff.Unified`, `atomicfile.Write`. Never `util`, `common`, `helper`, `misc`, `types`, `api`, `model`; never the name of a standard package; never a word callers want for their own variables.
- **A file** is lower-case words joined by underscores, named for what it holds: `add_menu.go`, `one_shot.go`, `view_chat.go`. Words are never run together (`addmenu`), except where the joined word is the package's own name (`atomicfile.go` in `atomicfile`) or one word in English (`dropdown`, `websocket`). Files of one part of a package share its word first (`view_chat.go`, `view_spec.go`; `rules_plan.go`, `rules_spec.go`). A file built under a constraint ends in it: `_darwin`, `_unix`, `_other` for the platforms not named, `_nowindow` for the build without the window. Its test file is its name and `_test`. Never `util.go`, `helpers.go`, `common.go`, `misc.go`: what is in them belongs beside what uses it.
- **A name in Go** does not repeat its package: `models.Load`, not `models.LoadModels`. MixedCaps, never underscores; an initialism keeps one case: `URL`, `ID`, `ServeHTTP`. No `Get` on a getter. A name's length follows its reach: one letter in a three-line loop, a word across a package.
- **A type** is a noun for what a value is (`Change`, `Report`, `Price`); **a function** is a verb for what it does (`Load`, `admit`, `bringUp`), or a noun for what it returns when it does nothing else (`Default`, `Timings`); **a boolean** reads as a statement (`Closed`, `TestGround`, `ahead`).
- **An interface** is named for what its holder is or can do: of one method, that method and `-er` where English has the word (`Readier`, `searcher`, as `fmt.Stringer`), else the role (`Document`, whose one method is `Markdown`) or what the holder can be held to (`Shaped`); of more, a noun for the role (`Estate`, `Executor`, `Reader`). It is declared where it is used.
- **A receiver** is one or two letters from its type, the same on every method of the type.
- **A constant or variable** at package level is a noun for the value, never a `k` or an all-caps prefix; a pattern is named for what it matches (`lowerWords`), not `re1`.
- **A test** is named as a sentence of what holds, at least three words: `TestAnAnswerCutOffIsAskedAgain`, not `TestParse`.
- **A key** this framework writes or reads as its own — in `config/`, in a settings file, in a document or index it keeps — is lower-case words joined by underscores: `backoff_first`, `show_landed`, `test_ground`. A key of a format another system defines keeps that system's spelling (`textDocument` for a language server, `mergedAt` from GitHub), and a model's or provider's name is spelled as its owner spells it (`deepseek-chat`). A unit is the last word of a key that has one: `suite_time`, `pack_tokens`, `budget_usd`.
- **A file of configuration** is one plural or mass noun for what it holds: `tuning.json`, `timing.json`, `models.json`, `languages.json`, `catalogue.json`.
- **A task** of `mise` is a lower-case verb or noun, words joined by hyphens, a group before a colon: `test`, `deploy`, `server:mail-lock`.
- **A document** under `docs/` is lower-case words joined by hyphens: `data-model.md`.

`test/architecture` (`names_test.go`) fails the build on a file not in lower-case words or named `util`, `common` and the like; an underscore in a Go name; a type whose receivers have two names; a test named in fewer than three words; a key of `config/` not in lower-case words; and a JSON key with a space.

## Errors, contexts and goroutines

- An error is handled or returned, never dropped silently; where one is deliberately ignored, a comment says why.
- An error says what was being done and adds what the error it wraps does not already say; it starts in lower case and ends without a full stop. Wrap with `%w` at the end where a caller may ask what it was, `%v` where it may not. Errors are told apart with `errors.Is` and `errors.As`, never by their text.
- An error is either logged or returned, not both.
- No `panic` for an ordinary failure.
- `ctx context.Context` is the first parameter of whatever may wait, and is never kept in a struct.
- Every goroutine's end is plain from the code that starts it, or written beside it.

## Comments

- Every package has one doc comment, directly above its `package` clause in one file. Every exported name has a comment that is a full sentence beginning with that name.
- A comment says why, or what is not obvious; it does not narrate the code, and does not tell the story of the incident that led to it (rule 20).

## Tests

- A test of a package lives beside it, in the file named after the file that holds what it tests (`pack.go`, `pack_test.go`), and nowhere else: a test file names a file of its package, so every test has one place and no two files test one thing. A behaviour that spans files is tested in the file of the function that carries it out (`Run.Start` in `flow.go`, so `flow_test.go`). A test file is renamed, or its tests moved, when what it tests is; helpers a package's tests share live in the test file of the file they serve most.
- A test of the whole — the rules over the tree, a task's script, the program end to end — is not a test of one file. It lives under `test/`, one directory a kind (`test/architecture`, `test/deploy`), runs from the module's root, and the root holds no test. `test/architecture` fails the build on a test file that names no file, and on a test at the root.
- A test's name says the behaviour, as a sentence: `TestAnAnswerCutOffIsAskedAgain`.
- No assertion library: `if got != want { t.Errorf(...) }`. A failure says what was called, with what, what came and what was wanted, in that order: `Price(%q) = %q, want %q`. It is written for someone who is not its author.
- `t.Error` by default, so one run shows every failure; `t.Fatal` when what follows cannot run — a failed setup, a nil that would panic. `t.Fatal` only from the test's own goroutine.
- Many cases with one check are a table of named cases run as subtests (`t.Run(tc.name, …)`); cases that need different checks are different tests.
- A helper calls `t.Helper()`, does setup or teardown, and leaves the judging to the test; teardown is `t.Cleanup`, a directory is `t.TempDir()`.
- Structures are compared whole, not field by field. Output that is serialised is parsed and compared for meaning, not byte for byte.
- A test is independent of every other and of the order they run in; it calls `t.Parallel()` unless it changes something shared — the environment, the working directory, a package variable — and then says so.
- A test does not wait on the clock. What it waits for is a signal — a channel, a callback — or, where the code gives none, a condition polled up to a deadline; never a `time.Sleep` that is long enough on this machine today.
- A real implementation over a double: a temporary directory over a fake file system, a local server over a fake client. Where a double is needed, it is named for what it does (`answersOnce`, `neverAnswers`) and lives in the test.
- Nothing in a test reaches the network or a paid model. A model's answers come from a stub or a recorded tape.
- `mise run test` (`mise-tasks/test`) is the gate: `gofmt`, `go vet`, and every test under the race detector. It passes before every commit.
