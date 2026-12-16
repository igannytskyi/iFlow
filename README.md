# iFlow

[![CI](https://github.com/igannytskyi/iFlow/actions/workflows/ci.yml/badge.svg)](https://github.com/igannytskyi/iFlow/actions/workflows/ci.yml)
[![Code: BUSL-1.1](https://img.shields.io/badge/code-BUSL--1.1-blue)](LICENSES/BUSL-1.1.txt)
[![Docs: CC BY-SA 4.0](https://img.shields.io/badge/docs-CC%20BY--SA%204.0-lightgrey)](LICENSES/CC-BY-SA-4.0.txt)
[![Go](https://img.shields.io/github/go-mod/go-version/igannytskyi/iFlow)](go.mod)

## What iFlow is

A framework for software development and maintenance carried out at scale by autonomous agents.

- **Goal.** To make the development and maintenance of software an activity carried out at any scale by autonomous agents: a person contributes the intent and the criteria of an acceptable result, is free not to take part in how it is achieved, and is able to verify it at will; and the volume of such work is limited only by the resources one is willing to spend on it.

## How it differs from other systems

- It is not a chatbot or a thin wrapper around one: it is a method with named artefacts, and every area after acceptance is judged at its boundary by a mechanical gate.
- A person supplies intent and acceptance criteria, and may verify the result at will; taking part in how it is achieved is optional.
- Each piece of work is one agent asked once — the author, a reviewer, the planner, a reviewer of the plan, and one executor per unit — rather than one free-running conversation.
- Every run is carried by one service, so the window, the terminal, `iflow run` and a server see the same work, and a run goes on when its screen closes.
- A change lives in its own folder with seven artefacts, an append-only record, its candidates, its evidence and what it cost; that folder is kept with the estate, not here.
- On a server, each change lands alone as a pull request, `iflow/<change>`; merging it is the person's.

## Status

Working, early. One Go program carries a task from a sentence to a landed change: agents state the criteria, a person accepts them, and every area after that runs by itself, judged at each boundary by a mechanical gate.

## Use

With `iflow` on PATH, or run `./bin/iflow` once `bin/iflow` is built (see *Build, install and check from source*):

```bash
iflow tui [project]                     # the path in a terminal: tasks, areas, the units as a graph, what each changed (d), the conversation beside them
iflow desk <project>...                 # the same in a window
iflow run [--accept|--ask] <project> <task>  # carry a task, printing each step
iflow models [--try]                    # which model does each piece of work; --try asks each one
iflow stop <change>                     # stop the run carrying a change, wherever it was started
iflow resume [--accept|--ask] <change>  # carry a stopped change on from where it stopped; one carried now is watched, its question shown
iflow reopen [--accept|--ask] <change> <1|2> <what is to change>  # carry a change again in its own
                                        # folder, from its specification (1) or its plan (2)
iflow close <change> <why>              # close a change that will not be finished
iflow settle <change> <n> <decision>    # close an escalation the change raised by your decision
iflow service status                    # the service: which build, since when, how many runs
```

- Every run is carried by one service, whichever screen started it: the window, the terminal and `iflow run` see the same runs, and a run goes on when its screen closes.
- The first screen opened starts the service; a screen of a later build replaces it, stopping its runs where they can be carried on and carrying them on in the new one — so a new build never needs the service killed by hand.
- A service carrying the bench's runs, which are not carried on, is left as it is until they end; a build is its code, so the copy signed into the app bundle is the same build as `bin/iflow`.
- `iflow service status`, `iflow service start`, `iflow service stop`, `iflow service restart`, and `iflow service log` do the same by hand.
- A service systemd keeps (`IFLOW_KEEPER=systemd`, as on a server) is never started, ended or replaced by a screen: one that finds it not listening, as while a deploy restarts it, waits for it (`tuning.service.kept`, 3 minutes) and reconnects.
- The workbench shows each area as the task passes through it, every object it hands on, what the gate said at each boundary, what the agent did step by step, and what each step cost — model, tokens and money.

### One run of a task

- In the window, **+ New intent** under a project or Cmd/Ctrl+N starts one: type what should change and press Enter; the specification then waits for you to accept it or send it back.
- In the terminal, `iflow tui [project]` carries the task by the same service.
- As one command, `iflow run [--accept|--ask] <project> <task>` carries a task and prints each step.
- A task at work can be stopped, wherever it was started; one that stopped is resumed from where it stopped — a specification not yet accepted is put to you again as it is, a plan made is carried on from admission, units all carried are judged and landed — or carried again with something changed, or closed.

### The window

- Each task opened is a tab across the window's top, naming it, its project and how it stands (turning while it works, `!` where it waits for you), and the Dock's badge counts the tasks waiting for you.
- Under a tab the task is windows, as a terminal of panes lays its panes: the progress, a window of one line, its steps — each phase marked with how it stands — and under them, while the task waits for you, what it waits for.
- Over the phase's window, listing what the phase produced by kind: the intent, the specification, the criteria, the plan, the units, the candidates, the verdicts.
- The work's window shows what the phase's agents did: each step, each call with what it cost, what it was handed, the reviews, and in the execution each unit's agent beside its diff.
- The costs show the money, the time and the calls, with what each phase took and cost, the tokens and what each agent cost and was handed, each opened by a click.
- A click on an artifact opens it in a window of its own (the specification as its document, a unit as its ticket, a candidate as its diff); a click on a step shows that phase.
- Every window is split, maximised or closed from its title, carried by its title to be laid beside, over or under another — the half it would take is shown before it is let go — and the boundaries between them are dragged.
- The conversation is a window of the task's like the others, under the work: what was said, and under it the box you write in — to ask, to run an intent or, while the task waits for you, to say what to change.
- ⌃Tab and ⌃⇧Tab move along the tabs; ⌘1…⌘9 choose a project, ⌘N a new intent.
- *Activity*, beside *Projects* at the sidebar's top or ⌘., lists every task of every project by how much it needs you: waiting for you, stopped, landed, working, closed.
- ⇧⌘P opens the commands: type a few words of a command, a project or a task, and Enter runs the one marked (↑ and ↓ move the mark).
- The tabs are kept, and the window opens on them as they were left.

### In the window

- **+ New intent** under a project, or Cmd/Ctrl+N: type what should change, Enter starts it; the specification waits for you to accept it or send it back.
- What waits for you is first in the sidebar, under *Waiting for you*, in every project; a click opens the task at the phase that asks.
- Its question stands in a band over the task's progress with the answers that need no words — *Accept* and *Change it myself* — and while it waits the box at the foot is in **Change**: what you write is what you want changed, and Enter sends the task back with your words, for the author to write the specification again from them.
- While a finished change waits for you to judge it, a click on a line of its diff — the whole change's, or a unit's — opens a box to write a note on that line; the notes stand under their lines, and go with the change, each with its file, line and text, when you send it back.
- The box at the foot **asks** or **runs**. Asking talks with the model about what is on view: each task has its own conversation, handed that task's specification, plan and record, and the model may read the repository before it answers. *Make it an intent* turns an answer into a task.
- A task's problems and escalations open from the chip under its heading. Each can be fixed in the task itself — carried again from its specification or from its plan, with what is to change — or by a new intent; an escalation can also be settled by a decision, kept with your others.
- Cmd/Ctrl+1…9 choose a project; Cmd/Ctrl+. turns the sidebar to the Activity; Shift+Cmd/Ctrl+P opens the commands; Escape closes the commands, the open object, handover, foundation page, then the settings.
- **Settings** at the bottom left: which model does each piece of work, and what each costs.

### On a Mac

- On a Mac the window can also live in an app bundle; after copying a new `iflow` into it, sign the bundle again (`codesign --force -s <identity> <bundle>`), or macOS starts the program without showing its window.
- Its icon is drawn by `internal/screen/icon`: the window shows it in the Dock however it was started, `bin/iflow desk` too.
- `go run ./cmd/iflow-icon icon.png` writes it out; the command's documentation says how to make the bundle's `Contents/Resources/iFlow.icns` from it, which `CFBundleIconFile` in `Info.plist` names.

### Judging the work

These commands judge the work:

```bash
iflow check <changes/slug>              # one change, against every rule
iflow bench [--set review=1] [--label x] # the reference tasks (examples/bench.json), carried by
                                        # the service — shown in the window and iflow tui —
                                        # every question answered yes: what each came to and cost
iflow bench --suite examples/real.json  # real tasks of this repository's history, three times
                                        # each, judged by the tests the person wrote with them
iflow check --status [dir]              # every change, at a glance
iflow check --repeat <slug>             # run what claims to repeat, twice
iflow check --escalations               # what the method still owes itself
iflow check --arbiters                  # run every arbiter of the framework
iflow check --mutate                    # break each rule, see who notices
iflow check --unused                    # fields nobody reads, codes nobody checks
iflow plan <changes/slug> [--draft]     # what the estate says about a specification
iflow estate <question>                 # what a change reaches, what judges it, the code to change
iflow baseline <project>... [--method]  # the present way of working, and the method beside it
iflow measure <project>...              # what the estate model is worth
iflow adopt openspec|speckit <folder>   # another method's change, read as intent and criteria
iflow describe <change>...              # the whole specification of changes carried before it was whole
iflow migrate [--dry] [changes...]      # every change written in the data model, as JSON
```

## Models

- Each piece of work is one agent, asked once: the author of the specification, a reviewer of it, the planner, a reviewer of the plan, and one executor per unit.
- Which model each role uses is kept in `models.json` in the user's configuration directory (on a Mac, `~/Library/Application Support/iflow/models.json`), written on the first start, as `provider:model`:

```json
"roles": {"author": "openrouter:z-ai/glm-5.3-flash", "reviewer": "openrouter:z-ai/glm-5.3-flash",
          "planner": "openrouter:z-ai/glm-5.3-flash", "executor": "openrouter:z-ai/glm-5.3-flash"}
```

- Providers are any server speaking the OpenAI chat protocol (OpenRouter and DeepSeek are described; a local Ollama is one more entry), or `claude-code:<model>`.
- A key is never kept in the file: it is read from the variable the provider names (`OPENROUTER_API_KEY`) or, on a Mac, from the keychain, where its owner puts it once:

```bash
security add-generic-password -s iflow.openrouter -a iflow -w
```

- `iflow models` says which model does what and whether its key is found.
- The environment overrides:

| Variable | What it does |
|---|---|
| `IFLOW_MODEL` | every role on this model, as `provider:model` |
| `IFLOW_EXECUTOR=agent` | units handed to Claude Code's own agent instead of one-shot agents |
| `IFLOW_BUDGET_USD` | the most one change may spend, all its models together, over what Settings keep; $2 when neither says |

## Settings

- Runs are carried by the service, so these are read when it starts: after changing one, `iflow service restart`.
- The models of the roles, how hard each thinks, which provider serves them (the cheapest by default, or the fastest), the budget of a change and the rounds of review are switched in Settings — the window's, or the terminal's (`,` in `iflow tui`) — and every change started after uses them.
- Every other bound the work is held to is a setting too, under `"tuning"` in `models.json`: how much one agent is handed, how long it may go without changing a file, how far it reads, how much of a conversation is sent again, how often a model is asked again, how long a screen waits on the service.
- The file holds only what was changed; whatever it leaves out is the default, which [`internal/tuning`](internal/tuning/tuning.go) lists with why each is what it is.
- Durations are written as `"15m"` or `"2s"`:

```json
"tuning": {
  "agent": {"stall_time": "20m", "whole_lines": 400},
  "flow": {"pack_tokens": 24000}
}
```

## Build, install and check from source

- [mise](https://mise.jdx.dev) and a C compiler are needed for the language grammars and the window.
- `mise.toml` pins the tools iFlow is built and checked with — Go, and the Node and Python the estates its tests carry are written in — and its tasks build, check and install it.

```bash
mise install          # the tools, at the versions pinned
mise run install      # builds bin/iflow, puts it in ~/Applications/iFlow.app if there is one, and replaces
                      # the running service with this build, carrying its runs on
```

- `mise run build` builds only; `mise run test` checks everything; `mise run replay` carries the recorded runs again.
- Each task is a script in `mise-tasks/` that runs as well without mise (`./mise-tasks/install`), with Go 1.27 or later on the PATH.
- Put `bin/` on your PATH, or run `./bin/iflow`.

### Starting the workbench

From a clone of this repository:

```bash
mise run install                        # bin/iflow, the app, the service
iflow models                            # every role should say "ready"; if not, add the key as above
iflow desk ~/code/my-project            # opens the window with that project in it
```

- `iflow desk` with no project opens the projects it remembers from last time, or the examples that come with the framework when there are none.
- More projects are added with **+** at the top of the window's sidebar, and are remembered.
- If `iflow` is not found, run it as `./bin/iflow desk`.

### Test runners

An estate's tests are run by the runner it keeps, or by its language's:

- An estate may keep its own test runner as `test.sh` at its root: run with no arguments it runs every test; run with names, one an argument — each a regular expression matching the test's name — it runs those tests.
- Without one, the runner of the estate's language is used (`go test`, pytest, `node --test`).
- `mise run test` checks everything in this repository.

## On a server

The server's names, set in `mise.local.toml`:

```toml
[env]
IFLOW_DOMAIN = "iflow.example.dev"   # a name in a zone on Cloudflare
IFLOW_REGION = "ams3"                # DigitalOcean's; IFLOW_SIZE as well, s-2vcpu-4gb by default
```

```bash
mise run server:keys      # once: names the pages that make a DigitalOcean, a Cloudflare and a GitHub token, asks for
                          # them, keeps each in the keychain (iflow.digitalocean, iflow.cloudflare, iflow.github)
mise run server:create    # the droplet (its price asked first), its first boot, the DNS record; then server:setup
mise run deploy           # this checkout's commit, pushed, built there; the service restarted, its runs carried on
mise run server:mail-lock # once: SPF, DKIM and DMARC records saying the domain sends no mail, so none is forged
mise run server:log       # what the service and Caddy said
mise run server:destroy   # the droplet and the record, once its name is typed
```

- Setup builds and configures the server: `mise run server:setup`.

### Setting the server up

- `mise run server:setup` builds iFlow there (`mise run server:build`, without the window).
- It makes the service's token and writes the providers' keys and GitHub's token from the Mac's keychain into a file root owns and the service alone reads.
- It installs the units and gives the Mac the server (`iflow remote add`): the terminal's screens then speak to it.

### Projects on a server

- The window speaks to both, this Mac's service and the server's, and shows each one's projects under its name.
- A project is added to either with the **+** beside it: a server's opens the repositories its GitHub token reaches, found by name, or one added by its URL — a server's projects are repositories, since what lands there reaches the person only through one; this Mac's, a folder chosen or a repository cloned by its URL.
- A repository added there is cloned into `~/projects` — a private one too, with the GitHub token; an empty one takes its first landing as its branch, and every landing after it is a pull request.

### How a server's project is shown

- A server's project it shows as one of its own: it keeps a copy of each one's changes (in the user's cache folder), brought to how they stand there once a second, and asks the server for what it does not copy — diffs, agents' traces, what the estate says.
- Changes to one project are carried side by side, each unit in a copy of its own; one at a time enters the project, as a merge queue lets one at a time onto its branch.
- Where the project's origin is on GitHub, the server keeps its clone a checkout of it: a new change starts from it brought up to origin, taking what was merged there.
- A change is written in a git worktree of its own, which holds what the project versions. Files git ignores that its build or tests need are named in `.worktreeinclude` at the project's root, written as `.gitignore` is, and are copied in.
- What lands is committed on a branch of its own, `iflow/<change>`, and the clone is put back on its branch as it was: that branch moves only by a merge, so a change refused or closed is under no run after it.
- The commit is laid alone on origin's branch in a worktree of its own, pushed, and opened as a pull request — so each intent's pull request holds that change alone, whichever is merged first.
- One that cannot stand on origin's branch alone is offered on what is under it, and says so.
- The landing names the pull request. Merging it is the person's.

### The certificate and the firewall

- On the server the service listens on `127.0.0.1` alone.
- Caddy, a process apart, holds the certificate — gets it from Let's Encrypt and renews it — speaks TLS 1.3 with the post-quantum hybrid key exchange, and passes the protocol's WebSocket on.
- Anything else it answers with the site's one page, static files from [`deploy/site`](deploy/site), put in place by every deploy.
- The firewall lets in SSH and HTTPS and nothing else.
- A token is never an argument or a file in the repository: it goes from the keychain to where it is used on a standard input.

## The repository

| | |
|---|---|
| [`docs/`](docs/) | All of the documentation: the research, the process drawn, the method's vocabulary, codes and rules, and the shapes of the artefacts. Start at [`docs/README.md`](docs/README.md) |
| [`AGENTS.md`](AGENTS.md) | How any agent works in this repository. Tool-neutral and the single source; `CLAUDE.md` and the skill point at it |
| `cmd/iflow` | The program |
| `internal/` | The framework, by area: the method and its gate, the estate and the language readers, the agents and their models, the flow through the areas, the service, and the screens — laid out in [docs/code.md](docs/code.md) |
| `examples/greeting` | A small estate with changes carried through the method, the first written by hand and the second by agents |

- A change carried through the method lives in a folder of its own — seven artefacts, an append-only record, its candidates, its evidence and what it cost. That folder is the output of using the framework on one estate and is kept with that estate, not here.

## Licence

- Documentation is under [CC BY-SA 4.0](LICENSES/CC-BY-SA-4.0.txt) — read, cite, translate and adapt it, including commercially, with attribution and under the same terms.
- Source code is under [BUSL-1.1](LICENSES/BUSL-1.1.txt): production use is permitted except as a hosted service or in competition with the Licensor, and each version converts to AGPL-3.0-or-later on its Change Date.
- See [LICENSE](LICENSE).
- Copyright (c) 2026 Illia Gannytskyi. The Licensor retains the right to license this work on other terms.
