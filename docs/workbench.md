# The workbench

`iflow desk`: where a person states intents, reads what agents wrote, decides, and watches the work go along the path.

## Goals, in the order they win

1. **Instant.** Every action is answered in the next frame, and a frame takes well under a millisecond. There is no compromise on this and no exception for any view.
   - A frame does no input or output and no heavy work. It lays out what is already in memory.
   - What the window shows from disk is read once and kept until something changes it — a project read again, a run's step, a check's answer — and only then read again.
   - Anything slow — reading a project, asking the gate, reading the estate, a model's answer — runs beside the window, never in it, and asks for a frame when it is done.
   - Whatever a person does — a click, a key, a word typed or dictated — asks for the next frame at once, rather than waiting for the next event that happens to come.
   - A test holds every view of a real project under its budget, and fails the build when one is not.
2. **The work, not a dashboard.** A task is its progress, what each phase produced and what its agents did. Nothing is shown that the person cannot act on or does not need to decide.
3. **Everything in view that costs.** Money, tokens and what each agent was handed are always beside the task.
4. **The method where it applies.** Its words appear where they are needed, never as a page to read first.

## Layout

- Projects on the left. First, in every project, what waits for the person, opened at the phase that asks; then the projects, and under the one chosen a new intent, the tasks still active — running, waiting, stopped — and, folded until asked for, those that landed or were closed. Settings at the foot.
- A project chosen shows the project: what it has cost, how its tasks stand, and the foundations — areas 7 to 13 — that hold for every task rather than for one.
- Each task opened is a tab across the top, naming it, its project and how it stands. Under a tab the task is windows, as a terminal lays out its panes: its progress, one line of steps and what waits for the person; the phase's window, what the phase produced; the work's window, what its agents did; the costs; and the conversation, with the box for the next question, intent or answer at its foot. An artifact clicked opens in a window of its own.
- Every window is split, maximised or closed from its title and carried by it beside, over or under another; the boundaries between them are dragged. The tabs and their windows are kept, and the window opens on them as they were left.
- The window is a screen of the service: what it shows of a run, a change's check, the estate or a conversation it asks the service for, and it acts by asking the service.
