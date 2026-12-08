# How the framework's code is written

The rules the Go of this repository is held to: where a package goes, what it may import, what it is called, how it reports a failure, how it is tested. They are the Go project's own guidance — [Organizing a Go module](https://go.dev/doc/modules/layout), [Go Code Review Comments](https://go.dev/wiki/CodeReviewComments), [Go Test Comments](https://go.dev/wiki/TestComments), [Package names](https://go.dev/blog/package-names) — and [Google's Go style](https://google.github.io/styleguide/go/), applied here; where this file is silent, they decide. What is checked mechanically says by what; the rest is for review.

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
| 3 documents | `method/artifact` `service/protocol` `sandbox` | The documents of a change, the messages of a screen, where a project's command runs |
| 4 what is known | `method` `method/ledger` `estate` `language` `agent/harness` `agent/models` `screen/home` | The method as data, the system and the languages it is written in, who works in it, the person's settings and projects |
| 5 judgement | `method/gate` `estate/measure` | What a change's evidence decides |
| 6 carrying | `flow` `agent/chat` `screen/workspace` | One task through the areas |
| 7 the service | `service` | Every run, for every screen; where settings become what a run is carried out with |
| 8 screens | `screen/ui` `screen/tui` | What a person sees |
| 9 commands | `screen/cli` | What a person types |
| 10 programs | `cmd/iflow` `cmd/iflow-icon` | Starting it |

- A package imports only from levels below its own. Two packages on one level do not import each other; when one must, it belongs a level up.
- A screen — the window, the terminal — shows what the service holds and asks the service to act. It reads the method's data — documents, the workspace, the messages of the protocol — and never imports what carries or judges the work — `flow`, `agent/harness`, `agent/chat`, `method/gate`, `estate`, as `layout_test.go` names them. Whatever a screen needs of them is a method of the protocol.
- Nothing outside `screen/` and `cmd/` imports a package under `screen/`: the service knows no screen.
- No bound is written into the code that uses it. A number or a time a person may want otherwise — how much an agent is handed, how long it may go without progress, how often a request is sent again, how long a screen waits — is a field of `tuning`, with its default and the reason for it there, read from the person's settings and handed to whoever is held to it; a zero field is the default. What stays a constant is what is defined rather than chosen: a file's name, a format's or a protocol's version, a system's code, an exit status, the width of a drawn line, and the shape of an algorithm — how a long output is condensed, how a file's change time is trusted.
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
- A comment says why, or what is not obvious; it does not narrate the code.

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
