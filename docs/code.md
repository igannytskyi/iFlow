# How the framework's code is written

The rules the Go of this repository is held to: where a package goes, what it may import, what it is called, how it reports a failure, how it is tested. They are the Go project's own guidance — [Organizing a Go module](https://go.dev/doc/modules/layout), [Go Code Review Comments](https://go.dev/wiki/CodeReviewComments), [Go Test Comments](https://go.dev/wiki/TestComments), [Package names](https://go.dev/blog/package-names) — and [Google's Go style](https://google.github.io/styleguide/go/), applied here; where this file is silent, they decide. What is checked mechanically says by what; the rest is for review.

## What a clean framework is

![The code: a general core, its plug-ins, and the sandbox every command runs in](images/structure.svg)

These rules come first; every section after them applies them. They are drawn from the Go project's guidance above and from the practice of writing frameworks: ports and adapters ([Cockburn](https://alistair.cockburn.us/hexagonal-architecture/)), a functional core in an imperative shell ([Bernhardt](https://www.destroyallsoftware.com/screencasts/catalog/functional-core-imperative-shell)), parsing at the boundary ([King](https://lexi-lambda.github.io/blog/2019/11/05/parse-don-t-validate/)), and making illegal states unrepresentable ([Minsky](https://blog.janestreet.com/effective-ml-revisited/)). A change that breaks one is not made, however small, and a rule found wrong is changed here first, never quietly broken.

### The core and its plug-ins

1. **The core is the method, and only the method.** Its packages are named below, under imports. They carry a task through the areas, keep its documents and judge them. They name no language, tool, runner, model vendor, file extension, or phrase of any program's output; `layout_test.go` fails the build on one. The core would read the same if every language and tool were renamed.
2. **A specific is a plug-in: one value of a type the core declares.** A language is a `language.Language`, a tool's keeping is a `tooling.Tool`, a file's tree is the reader's. Each lives in its own file and is listed once, by hand, in its package's `known`. Nothing registers itself in `init`, so the full set is read in one place. Adding a language means one file and one entry in that list; nothing else changes.
3. **The core asks a plug-in and reads its typed answer.** Answers are commands as `[]string`, reports as `testrun.Report`, files as names and contents. The core never compares a plug-in's name (`if l.Name == "go test"`) and never interprets what a plug-in's program said; the plug-in parses that, once.
4. **Effects at the edge, decisions in the middle.** What decides — the order units run in, whose a failure is, a rule of the gate, a verdict — is a pure function of typed values. It does no I/O, reads no clock, no environment and no randomness, and so is tested by a table of cases and replayed exactly. What acts — running a command (only through `sandbox.Run`), files, the network, a model, the clock — stays in the shell: a step of `flow`, the sandbox, the service. The shell hands its results in as values.

### Data, not prose

5. **Everything that crosses between areas, units, agents and plug-ins is typed data.** A role, a dependency, an outcome or a test's result is a field with a type, a schema and a validation. It is never a convention in prose, a prefix in a title, a marker in a prompt, or a regular expression run over what an agent or a runner wrote. Where something is inferred from text today, that is a defect to remove, not a pattern to repeat.
6. **Parse at the boundary, once.** Text from outside — a model's answer, a runner's report, a file, a setting — becomes a type where it enters. Past that point only the type is read. A runner that writes no report for machines is judged by whether it passed as a whole, never by reading its prose for which test failed.
7. **Illegal states cannot be built.** A set of codes is a type with its values, not a string. Absence is a pointer or an empty field marked so, not a sentinel value. A value that holds only when two fields agree is one field, or is built by one constructor that checks it.

### Algorithms

8. **Every algorithm is a known, general one, with its invariant said.** For example, an order of units is a topological order of a graph of what builds on what; what a change broke is the difference of two sets of typed results; the files a scope names are a prefix match. Its comment states what holds before and after. Its cost is in proportion to its input, and a quadratic one says why it is bounded.
9. **Deterministic and total.** The same input gives the same output: a map whose order reaches the output is ranged in sorted order, and randomness is seeded and recorded. Every input of the function's type is answered. A case that cannot happen returns an error that says so; it is not guessed past.
10. **A judgement is said to be one, and measured.** Where no algorithm decides — how a long output is condensed, how much an agent is handed — the choice is one named function with its reason, and is held on the bench (`iflow bench`), never tuned to one run's look.

### Configuration

11. **Three kinds of value, each in one place.** What the method defines — a code, a version, a file's name, a protocol's message — is a constant beside its type, or in `docs/method/conventions.md`. What a person may tune — a bound, a time, a count — is a field of `tuning` with its default and its reason. What an estate or a plug-in declares — its runner, its tools, its marks — is the plug-in's value or the estate's own file. No other literal is in code: no number chosen by eye, no host, path, model name, key or token.
12. **Settings are read once, at the edge, and handed down.** The service turns settings into what a run is carried out with. Below it, no package reads the environment or a settings file for itself. The sandbox's reading of what tools keep is the exception: that edge is where a project's commands meet the person's machine.

### No patches

13. **A fix is at the cause, general, and proven general.** A failure is fixed where it arises, by the model being made able to say what was meant. Its test states the general behaviour, not the instance that was seen. A fix that recognises one symptom — one wording, one language, one task, one model, one incident — is refused. Where the general fix is larger than the task, it is recorded in `docs/backlog.md` and the patch is not made.
14. **One place for each decision.** The order units run in, what a language needs, how a run is judged: each is defined once, as data or as one function, and read everywhere else. A second copy of a rule — in code, a prompt or a document — is a defect, because the two drift apart.
15. **What has no reason left goes.** When a model changes, the old way is deleted, not kept beside the new one. An older document is read by one upgrade function in `method/artifact` and nowhere else. Code nothing calls, a field nothing reads, and a flag kept "for now" are removed in the change that made them so.
16. **A comment states the invariant and its reason, not the incident.** Dates, runs, servers and "seen on" stories belong in the git history and the backlog, not in the code. A rule that exists because of one incident is stated as the general rule the incident showed.

### Shape

17. **Small packages, small interfaces, explicit dependencies.** A package is one idea. An interface is declared where it is used and holds only what is used. Dependencies are passed in — as fields of a config or parameters of a constructor — never reached through a mutable package variable or a singleton. A package variable is fixed after start: a table, a compiled pattern, a `sync.OnceValue`.
18. **Checked by machine where it can be.** The import order, the core naming no language or tool, `gofmt`, `go vet` and the race detector are tests run by `mise run test`. A rule here that a machine could check and does not is owed a check, recorded in `docs/backlog.md`.

## Layout

```
iflow.go              package iflow: embeds what the program reads of docs/
layout_test.go        the order of imports below, enforced
cmd/iflow/            the program: starts the commands or the window, nothing more
cmd/iflow-icon/       draws the icon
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

Imports run downward only, in this order. The table is read by [`layout_test.go`](../layout_test.go), which fails the build on a package the table does not place and on any import that runs upward:

| Level | Packages | What it knows |
|---|---|---|
| 1 bounds | `tuning` | What a person may tune, as data |
| 2 tools | `iflow` `atomicfile` `keychain` `fswatch` `lsp` `markdown` `machine` `tooling` `testrun` `textdiff` `github` `estate/reader` `agent/llm` `method/meta` `method/adopt` `screen/icon` `screen/notify` | Nothing of the method |
| 3 documents and running | `method/artifact` `service/protocol` `sandbox` | The documents of a change, the messages of a screen; where a project's command runs |
| 4 what is known | `method` `method/ledger` `estate` `language` `agent/harness` `agent/models` `screen/home` | The method as data, the system and the languages it is written in, who works in it, the person's settings and projects |
| 5 judgement | `method/gate` `estate/measure` | What a change's evidence decides |
| 6 carrying | `flow` `agent/chat` `screen/workspace` | One task through the areas |
| 7 the service | `service` | Every run, for every screen; where settings become what a run is carried out with |
| 8 screens | `screen/ui` `screen/tui` | What a person sees |
| 9 commands | `screen/cli` | What a person types |
| 10 programs | `cmd/iflow` `cmd/iflow-icon` | Starting it |

- The core is `flow` `agent/harness` `method` `method/meta` `method/artifact` `method/ledger` `service/protocol`: the method, carried. Not one string in it names a language, a tool or a file that marks one — every name, mark, extension and program that `language` and `tooling` know — as [`layout_test.go`](../layout_test.go) checks. The gate is left out of it because it judges the framework's own Go (R12, R22), not an estate's.
- A package imports only from levels below its own. Two packages on one level do not import each other; when one must, it belongs a level up.
- A screen — the window, the terminal — shows what the service holds and asks the service to act. It reads the method's data — documents, the workspace, the messages of the protocol — and never imports what carries or judges the work — `flow`, `agent/harness`, `agent/chat`, `method/gate`, `estate`, as `layout_test.go` names them. Whatever a screen needs of them is a method of the protocol.
- Nothing outside `screen/` and `cmd/` imports a package under `screen/`: the service knows no screen.
- No bound is written into the code that uses it. A number or a time a person may want otherwise — how much an agent is handed, how long it may go without progress, how often a request is sent again, how long a screen waits — is a field of `tuning`, with its default and the reason for it there, read from the person's settings and handed to whoever is held to it; a zero field is the default. What stays a constant is what is defined rather than chosen: a file's name, a format's or a protocol's version, a system's code, an exit status, the width of a drawn line. The shape of an algorithm — how a long output is condensed, how a file's change time is trusted — is a constant only when it is named once, with its reason, beside the one function that uses it (rule 10).
- Settings are data. Turning them into what a run is carried out with — models, executors, a tape to replay — is done once, in the service, which is the only package that knows both.
- An interface is declared where it is used, not beside what implements it, and only once something uses it. An interface brought in to break an import cycle means the packages are drawn wrong.

## Names

- A package is named for what it gives, short and in lower case, read at the call: `llm.Usage`, `textdiff.Unified`, `atomicfile.Write`. Never `util`, `common`, `helper`, `misc`, `types`, `api`, `model`; never the name of a standard package; never a word callers want for their own variables.
- A name does not repeat its package: `models.Load`, not `models.LoadModels`; `atomicfile.Write`, not `atomicfile.WriteAtomic`.
- MixedCaps, never underscores; an initialism keeps one case: `URL`, `ID`, `ServeHTTP`. No `Get` on a getter.
- A name's length follows its reach: one letter in a three-line loop, a word across a package. A receiver is one or two letters, the same on every method of its type.

## Errors, contexts and goroutines

- An error is handled or returned, never dropped silently; where one is deliberately ignored, a comment says why.
- An error says what was being done and adds what the error it wraps does not already say; it starts in lower case and ends without a full stop. Wrap with `%w` at the end where a caller may ask what it was, `%v` where it may not. Errors are told apart with `errors.Is` and `errors.As`, never by their text.
- An error is either logged or returned, not both.
- No `panic` for an ordinary failure.
- `ctx context.Context` is the first parameter of whatever may wait, and is never kept in a struct.
- Every goroutine's end is plain from the code that starts it, or written beside it.

## Comments

- Every package has one doc comment, directly above its `package` clause in one file. Every exported name has a comment that is a full sentence beginning with that name.
- A comment says why, or what is not obvious; it does not narrate the code, and does not tell the story of the incident that led to it (rule 16).

## Tests

- A test lives beside what it tests, in a file named after the file it tests (`pack.go`, `pack_test.go`), or after the behaviour when that spans files. A file is renamed when what it tests is.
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
