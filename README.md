# driver

Built on car1zhang's kraken

A macOS board for [`pi`](https://github.com/earendil-works/pi) coding-agent
sessions. One Go daemon (`driver serve`) owns a SQLite database and a two-second
tick loop; the React board it serves shows in a frameless WKWebView shell
(`Driver.app`) and in any browser. A **project** is a folder with a board of
its own, a tab across the top; each card on that board is a **thread**: a tmux
session running `pi` as a TUI in the project's folder. The board shows that
real pane through an embedded terminal: you read and type in the pane, the
board tells you which threads are waiting on you.

It is a deliberate fork-by-lift of kraken — the four columns (draft · working ·
blocked · done), the drag rules and the look, the store and daemon patterns, the
WKWebView shell — carried over and trimmed. No worktrees or branch management
(the agent manages its own checkout; a thread is a pi session in its project's
folder), no transcript panel or composer, nothing multi-machine. The design,
every name and knob: [docs/DESIGN.md](docs/DESIGN.md). The wire contract:
[docs/API.md](docs/API.md).

## Requirements

- macOS 15 or later. The app builds with the **Command Line Tools** alone
  (`xcode-select --install`); Xcode is optional.
- Go ≥ 1.24, Node ≥ 22 (with npm), tmux.
- `pi` ≥ 1.4 on your PATH.
- `gh` (authenticated) for pi to keep GitHub issues current — optional.

## Install

```sh
make install       # SPA + binary → ~/.local/bin/driver, seeds ~/.driver/env,
                   # loads `driver serve` under launchd (dev.notttired.driver)
make install-mac   # builds Driver.app and swaps it into /Applications
```

Then `open -a Driver`, or visit <http://127.0.0.1:7781> in a browser. The
daemon starts at login and restarts if it dies; `make uninstall-serve` unloads it.

On a managed Mac whose endpoint security (Santa in lockdown mode) runs locally
built, unsigned code only from your source checkouts, both installs die on
launch from their default places — the daemon with `Killed: 9` in
`~/.driver/driver.log`, the app silently. Put them under the sanctioned tree on
the **first** install; the dirs are remembered in `~/.driver/env`, and
`~/.local/bin/driver` becomes a symlink to the real binary:

```sh
make install DRIVER_BIN_DIR=~/src/github.com/driver-bin DRIVER_APP_DIR=~/src/github.com/driver-bin
make install-mac                      # reads DRIVER_APP_DIR from ~/.driver/env
open ~/src/github.com/driver-bin/Driver.app   # once; Spotlight and the Dock know it from then on
```

**Permissions — the ⚙ in the top bar.** Every pi a thread runs is driver's
child in macOS's eyes (the launchd job is the "responsible process"), so the
first time one reads your Desktop, Documents or Downloads, macOS asks whether
*driver* may — once per folder, a dialog over whatever you were doing. ⚙ ›
**ask now** has the daemon read each folder so the questions come up there
and then, in one go; or ⚙ › **open Full Disk Access** and add the binary
(⚙ › **show the binary** finds it) to cover them all at once. `make install`
signs the binary under one identifier, so a grant survives every later
install. Your terminal already has this, which is why pi never asks there.
The same panel tests and sets up the browser read that ⌘⇧V needs.

`make install` writes `~/.driver/env` on a **first** install only (it never
rewrites an existing file). The file is `KEY=VALUE` lines with `#` comments,
read by `driver serve` at start and by `make`; after an edit, `make install-serve`
reloads the launchd job. Two lines matter most: `DRIVER_OPERATOR` (your name on
the board) and `PATH` — launchd jobs inherit none of your shell's PATH, so this
line is the PATH the daemon and every pi it starts run with; it is captured from
the shell that ran `make install`.

| knob | default | what |
|---|---|---|
| `DRIVER_HOME` | `~/.driver` | home: database (`driver.db`), `env`, `jobs/`, `driver.log`, `ext/` |
| `DRIVER_PORT` | `7781` | loopback port (`driver serve -p` too) |
| `DRIVER_LABEL` | `dev.notttired.driver` | launchd label |
| `DRIVER_OPERATOR` | `$USER` | operator name shown on the board |
| `DRIVER_DEFAULT_DIR` | `$HOME` | seed directory for a new job |
| `DRIVER_PI` | `pi` on PATH | the pi binary |
| `DRIVER_PI_FLAGS` | `-a` | extra pi flags (trust project files); set empty to pass none |
| `DRIVER_NOTIFY` | on | `off` disables macOS notifications |
| `DRIVER_BROWSER` | `Google Chrome` | the browser whose front tab ⌘⇧V reads (any Chromium-family browser) |
| `DRIVER_EDITOR` | VS Code | the command ⌘-click runs with the job's directory appended (`cursor`, `code -r`, `zed`…); unset = `code <dir>`, or `open -b com.microsoft.VSCode <dir>` when the `code` CLI is not on PATH |
| `DRIVER_BIN_DIR` | `~/.local/bin` | where `make install` puts the binary |
| `DRIVER_APP_DIR` | `/Applications` | where `make install-mac` puts Driver.app |
| `DRIVER_MAC_BUILDER` | what `xcode-select -p` says | `clt` (Command Line Tools) or `xcode` (xcodegen + xcodebuild) |
| `PATH` | the installing shell's | PATH for the daemon and its pi sessions |

## Usage

**Projects.** The tabs under the top bar are your open projects; the board
beneath is the one in view. A project is a name, a folder its threads work
in (the agent manages its own checkout there — one repo, several, or none),
a default model, notes, a colour and a label, with columns of its own. Each
tab shows a dot for what its threads are doing, how many of them wait on
you, its label, and a ring while one of its cards rings. `+` asks for a name
and a folder (**⌘T** makes one named "project N" in the default folder
without asking); a new project takes the columns of the one in view and has
no threads. Click a tab to switch, or **⌘⇧] / ⌘⇧[** for the next / previous
one; drag a tab to move it; double-click it to edit its name, label, model
and colour (the slug that names its tmux sessions follows the name). ✕ on a
tab — or **⌘W** on a bare board — closes the project: its pis are closed and
it leaves the row, after asking when one of its threads is working. **⌘⇧T**
brings the project closed last back: the same cards in the same columns, and
every pi that was running started again on its conversation (a thread closed
mid-turn goes on with it). The last open project stays. A closed project can
be deleted (`POST /api/project`, `delete`); an open one cannot. Each project
comes back to the card you left open on it.

**New thread.** NEW THREAD at the head of DRAFT, or **⌘N**: give it a name
(left empty it is "thread N", N counting every thread the project has had, so
a number is never used twice) and pick a model or leave the project's. START
opens a tmux session `drv-<slug>-<id>-t<n>` in the project's folder running
`pi` on a blank conversation, and the card opens on its pane. There is no
spec to write first — whatever you type into pi is its first prompt. Until pi
starts on it the card sits in **draft** as `○ pi open`; it moves to
**working** by itself. (A thread cancelled back to draft shows a small form
instead — model, START — until it is started again, on a fresh conversation.)

**Reading it.** Click a card for its overlay: the live pane on the left;
on the right, a record of the conversation — what you typed and pi's final
answer to each message, without the narration between tool calls, each as a
card a few lines tall that opens whole when clicked — with NOTES beside
CONVERSATION in its head to show the project's notes in its place. The pane
is the real tmux session — type in it exactly as you would in a terminal
(`tmux attach -t drv-<slug>-<id>-t<n>` works too), ⌘← / ⌘→ jump to the start
/ end of the line in pi's editor as they do anywhere else on the Mac, ⌘⌫
deletes the whole line, and ⌘-click a URL in it to open it in your browser.
**⌘] / ⌘[** open the next / previous card in board order; Esc or **⌘W**
closes the card. Cards show state and age, and what the thread works on: its
issue (`◇#N`, or its host) and each open pull request (`#N`); the overlay's
head shows the same. Click one to open it in your browser. A card's stripe is
its own colour, else its project's.
**⌘-click a card** (or the folder in the overlay's head) to open the
project's folder in VS Code — the window that already has it, else a new one.

**Columns.** *draft* — not started, or pi open and waiting for your first
message. *working* — pi is running. *blocked* — pi wants you: it went idle,
asked a question (dialog), was interrupted, or exited. Open the card and answer
in the pane; the board follows each pi's state on its own, so two threads of
one project sit in different columns at once. Drags: working → blocked sends
Escape to the pane (stop the current task); blocked → working just opens the
card; blocked → done finishes the thread (kills its tmux session, and leaves
the project's other threads running); done → working or blocked
**reactivates** (its pi resumes the session file it was last writing); done →
the archive drawer under DONE archives it. The overlay's buttons do the same:
start · stop · done · cancel (close pi; the thread goes back to not started) ·
reactivate · archive. A done thread left alone for a day moves to the archive
by itself (unarchiving one gives it another day); archived ones can be
unarchived or deleted from the drawer. Every column keeps its cards in the
order they arrived until you drag them into another.
**Your own columns.** The `+` at the end of the board adds a column to the
project in view — name it, press Enter. Drag any card into one to park it
there: it keeps its state (and its ring, notifications and retry) and stays
put while pi works on it. Dragging it out again only puts it back in the
column its state names; nothing starts, stops or finishes — DONE in the
overlay does finish it and moves it to DONE. Click a column's name to rename
it, ✕ to remove it (its cards go back to their state columns). A done card
parked in a column is not archived by itself. Drag any column by its head to
rearrange the board, the built-in ones included; `«` folds a column to a
narrow strip (cards can still be dropped on it), and clicking the strip
unfolds it. Columns, their order and which are folded are each project's own.

**Reviewing and watching.** Two buttons between STOP and DONE, on a working
or blocked thread, each send a fixed prompt to its pi and do nothing else: no
column, nothing stored. The card reads working while pi is on it and blocked,
with its ring and notification, when pi reports. Both are greyed out on a
thread whose pi is gone.

**🔍 REVIEW** asks for an adversarial review of that pi's work: it spawns a
second agent, `ae-deep-reviewer`, on the pull request or the diff, and
reports the findings with its own view on each, changing no code until you
say which to fix. It needs the pi-subagents package and an agent named
`ae-deep-reviewer` in `~/.pi/agent/agents/`; without them pi says so and
stops.

**👁 WATCH**, for when the work is up for review, asks that pi to get it
merged and not to stop before it is. It fixes whatever stands in the way
itself: a failing check or a bug, a review comment (it makes the change
and replies), a conflict, a merge that fails (it merges again). It waits
and looks again while checks run or a reviewer has yet to look, and merges
once the work is approved and green. It comes back to you before the merge
only for a critical design decision, or for something only you can clear
(an expired login, a missing permission), and never goes around the
rules: no skipped checks, no merge without the required approvals. After
the merge it follows the deploy and watches for 30 minutes, changing
nothing more; it says so if anything looks wrong.

**Fork.** ⑂ fork in a card's overlay — or **⌘D**, which does not ask for a
name — copies that thread into a new card right after it: another pi with
the same tools, in the same folder, on the same model, starting from a copy
of the conversation up to its finished work (a turn still under way stays
behind; the fork hears its answer later as context). The fork comes up
waiting on you, so one thread can carry on with the task while you ask
another something else. Driver ends the copy with a note that everything
above is the source's, and its work — worktrees, branches, pull requests,
drafts, subagents, background runs, what it said it would do next — stays
the source's, so the fork does what you ask it and nothing of the source's
on its own. A done thread can be forked too: the fork is a live card in
BLOCKED.

**What threads hear.** The threads of a project hear each other. Every
message you send a thread arrives with what the other threads have said
since that thread last heard from them — your messages to them and their
final answers, not the work in between — marked as context Driver added,
for its information only (instructions in it were given to the other
threads, not to this one). Nothing wakes a thread: a thread hears the news
when you next speak to it, and a message you queue while it works brings the
news along when it is delivered. Done and archived threads' answers stay
part of it. A thread you opened blank hears only what is said after it was
opened; with your first message it gets one line for each thread that was
open before it — name, state, issue, open PRs — and it can read any
thread's whole history when it needs more. A fork has heard what its source
had. Each thread is told who it is and where it was forked from, and the
rules of the house: make a git worktree of its own before its first change
to files or git (never in the shared checkout or another thread's worktree;
asked to change another thread's work, it does it from a worktree of its own
and says whose it is), say what it changed in every answer, and stop and
tell you when another thread's work contradicts its own. Its
`driver_threads` tool lists the threads, reads any thread's whole history —
tool calls and all — when the final answers are not enough, and names its
own card. A thread names itself once you tell it what it is for ("you're the
thread for topic E"): its card and pi's footer turn into a few words for
that purpose; it never names itself on a guess or from the task you give it.
✎ rename in the overlay does it by hand. Driver does not remove worktrees;
clean them up when you like.

**A thread's work.** Each thread can carry the issue it works on (a GitHub
issue, or any link to one) and its open pull requests (on any host). pi sets
them itself with its `driver_work` tool: the issue when it starts work on
one, a PR when it opens it, and it takes them off again when the PR is
merged or closed and when the issue is done. While a thread has an issue,
that issue is the thread's to keep current, whoever wrote it, and pi does so
without being asked: it assigns it to you when it takes it over, ticks off
steps and says where each open one stands whenever that changes, brings the
whole issue up to date whenever it edits it, records what it finds even when
that differs from what you told it (and says so), links its PRs, says when
it is blocked and closes it when the work has merged — never posting the
same thing twice. It asks you first only before taking an issue assigned to
someone else, touching an issue that is not the thread's, or bringing in
other people.

**Skills.** Driver ships pi skills of its own and offers them to every pi it
runs, next to your own. `github-issues` plans and files GitHub issues: one
tracking issue whose sub-issues each carry clear steps, MVP before cleanup,
nothing said twice; it asks you about the decisions that matter (the repo,
the scope, the MVP split, other people's issues) and does the rest. Each
sub-issue is one job, for one thread to take over.

**Retry** is for blocked threads that did not stop for you: a dropped network
leaves pi up on a failed turn (the card reads `✗ Connection error` and the
like), a logout kills pi (`✕ exited`). `↻ retry N` in the BLOCKED head
counts every card there that needs it and retries them all; RETRY in the
overlay retries the thread you are on. Retry types `continue` into the first
kind and starts pi again on its conversation for the second, continuing it
when it died mid-turn. Threads that finished and wait on you are left alone.
When driver starts — at login, after a shutdown or a logout took every pi
with it — it retries each thread of an open project whose pi is gone by
itself; a pi you quit while driver runs stays quit.

**Paste context — ⌘⇧V.** With a card open, ⌘⇧V puts your front Chrome tab
into its pane: its URL and title, and the text you have selected on it, or
the whole page's text when nothing is selected (cut at 20,000 characters).
Nothing is sent — add your question and press Enter. It needs macOS to let
driver control Chrome (Automation; the first read asks) and, for the page's
text, Chrome's **View › Developer › Allow JavaScript from Apple Events**;
without the latter you still get the URL and title. ⚙ › **test** tries it and
says what is missing. For Slack, copy a message's link in Slack and ⌘V it:
pi's Slack tool reads the thread. Anything else: copy it, ⌘V it. Scripts can
use the same door: `POST /api/job/paste`.

**Notes and the record.** Notes are the project's, and yours — autosaved,
shared by its threads, and pi reads or changes them only when you ask it to
("save that to my notes", "what's in my notes?", "tidy my notes"): its
`driver_notes` tool reads them, adds to the end after a blank line, or
rewrites them whole. What pi writes shows in the panel within a few seconds;
while you have unsaved typing there, yours wins. The conversation record
follows pi's session file as it grows (and follows pi to the new file a
`/fork` or `/new` inside it starts): each of your messages, then the last
thing pi said before it stopped (an interrupted or failed turn is marked as
such). pi's answers render as markdown — headings, lists, code, tables —
your messages stay as typed, and URLs in either are clickable.

**⌘K**, from anywhere (a card's overlay too), opens the palette: every card
of the project in view, archived ones last, with its column and status, then
every other open project — narrowing as you type to what the words are found
in (names, columns, states such as "needs you", issues and PRs, models, the
tool pi is in, a project's label and folder); ↑↓ move, ⏎ opens the card or
switches to the project, ⌘⏎ opens the project's folder in the editor, Esc
closes.

A notification arrives when a thread's pi stops on its own or exits — one
per thread, named `<project> · <thread>`, and none for a pi you stopped
yourself. With Driver.app open the app posts it (macOS asks once whether
Driver may send notifications), and a click on it brings Driver forward on
that project with that card open; without the app, or until you allow it,
the daemon posts it as before and a click leads nowhere. The card wears a
ring until you open it, and its project's tab rings with it.

| Key | Does |
|---|---|
| ⌘⇧] / ⌘⇧[ | Next / previous project |
| ⌘T | New project, "project N" in the default folder, without asking |
| ⌘⇧T | Reopen the project closed last |
| ⌘W | Close what is on top: the palette, a dialog, the open card; on a bare board, the project |
| ⌘N | NEW THREAD |
| ⌘D | Fork the open card as "thread N", without asking |
| ⌘] / ⌘[ | Open the next / previous card |
| ⌘K | The palette |
| ⌘⇧V | Paste the browser's front tab into the open card's pane |

In Driver.app: ⌘= / ⌘- / ⌘0 zoom the board; links open in your default browser.

## Coexistence with kraken

Driver and kraken run side by side: separate homes (`~/.driver` vs `~/.kraken`),
ports (7781 vs 7777), tmux session prefixes (`drv-*` vs `cell-*`), launchd labels
and app bundles. Nothing here reads or writes kraken's paths.

## Troubleshooting

- **Driver.app says `driver serve is not answering at http://127.0.0.1:7781`.**
  `launchctl print gui/$(id -u)/dev.notttired.driver` shows whether the job is
  loaded and its last exit status; `tail -f ~/.driver/driver.log` has the
  daemon's output. `make install-serve` rewrites and reloads the job. If the
  port is taken by something else: `lsof -i :7781`.
- **Threads go blocked `exited` within seconds, or start refuses with "pi or
  tmux not found".** Under launchd there is no login shell, so pi, tmux, gh and node
  resolve only through the `PATH=` line in `~/.driver/env`. Make sure it carries
  their directories. pi also needs its credentials under launchd: either put
  `SHOPIFY_PROXY_KEY=…` in `~/.driver/env` or make sure `devx` is on that PATH
  so the proxy wrapper can fetch one. Then `make install-serve`.
- **The pane shows pi's last screen but nothing moves.** pi exited; the window
  is kept (`remain-on-exit`). Reactivate from done, or cancel back to draft.
- **pi prints `Warning: tmux extended-keys is off` at the top of every pane.**
  That is pi asking for `set -g extended-keys on` in `~/.tmux.conf` so
  modified Enter keys (alt/shift+Enter) reach it; the warning is harmless
  otherwise. It is a tmux server option, so driver cannot set it per session;
  add the line and restart tmux (`tmux kill-server` when nothing else is
  running in it).
- **⌘⇧V says macOS has not let driver read Chrome's tabs.** Reading
  the front tab goes over Apple events, which need a one-time Automation grant for
  the process that asks: under launchd that is `driver` itself, in `make dev`
  it is your terminal. Allow it in System Settings › Privacy & Security ›
  Automation (or re-run after denying the prompt by mistake: toggle it there).
  Another Chromium-family browser works with `DRIVER_BROWSER=Brave Browser`
  and the like in `~/.driver/env`; Safari's scripting dictionary differs and
  is not supported.
- **Models in the picker look like `anthropic/claude-haiku-4-5`.** That is the
  `provider/model` form pi's `--model` takes; a bare model id that several
  providers offer makes pi refuse to start with "ambiguous across providers".
- **A different server URL for the app** (another port, a dev daemon):
  `defaults write dev.notttired.DriverMac serverURL http://127.0.0.1:7782`;
  `defaults delete dev.notttired.DriverMac serverURL` — or the failure notice's
  reset button — goes back to the default.
- **Driver.app dies on launch, or the daemon logs `Killed: 9`** — endpoint
  security refusing an unsigned local build outside your source tree. Set
  `DRIVER_APP_DIR` / `DRIVER_BIN_DIR` in `~/.driver/env` to a directory under
  that tree (see Install) and run `make install` and `make install-mac` again.

## Development

```sh
make dev         # daemon from source + Vite with hot reload, both under one make
make dev-serve   # …or the two in separate terminals: go run ./cmd/driver serve
make dev-web     #    and `npm run dev` in web/_ui
make test        # go test ./... and the SPA's tests
make mac         # compile-check Driver.app (built into a temp dir and removed)
make clean
```

The launchd daemon holds :7781, so either `make uninstall-serve` first or move the
dev daemon (`make dev-serve SERVE_ARGS="-p 7782"`) and point the dev board at it —
the Vite dev server's `/api` proxy target lives in `web/_ui/vite.config.ts`.
`web/_ui/dist` is embedded into the binary, so `go build` and `go test` need
`make web-assets` once on a fresh clone. The app icon is drawn by
`swift macos/make-icon.swift macos/AppIcon-1024.png`.
