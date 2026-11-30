# driver

Built on car1zhang's kraken

A macOS job board for [`pi`](https://github.com/earendil-works/pi) coding-agent
sessions. One Go daemon (`driver serve`) owns a SQLite database and a two-second
tick loop; the React board it serves shows in a frameless WKWebView shell
(`Driver.app`) and in any browser. Every job is a tmux session running `pi` as a
TUI in a directory the job names, and the board shows that real pane through an
embedded terminal: you read and type in the pane, the board tells you which jobs
are waiting on you.

It is a deliberate fork-by-lift of kraken — the four columns (draft · working ·
blocked · done), the drag rules and the look, the store and daemon patterns, the
WKWebView shell — carried over and trimmed. No worktrees or branch management
(the agent manages its own checkout; a job is a directory and a pi session), no
transcript panel or composer, nothing multi-machine. The design, every name and
knob: [docs/DESIGN.md](docs/DESIGN.md). The wire contract: [docs/API.md](docs/API.md).

## Requirements

- macOS 15 or later. The app builds with the **Command Line Tools** alone
  (`xcode-select --install`); Xcode is optional.
- Go ≥ 1.24, Node ≥ 22 (with npm), tmux.
- `pi` ≥ 1.4 on your PATH.
- `gh` (authenticated) for pull-request status on link chips — optional.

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

**Permissions — the ⚙ in the top bar.** Every pi a job runs is driver's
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
| `DRIVER_BROWSER` | `Google Chrome` | the browser whose open tabs the links panel's `⊞ tabs` picker lists (any Chromium-family browser) |
| `DRIVER_EDITOR` | VS Code | the command ⌘-click runs with the job's directory appended (`cursor`, `code -r`, `zed`…); unset = `code <dir>`, or `open -b com.microsoft.VSCode <dir>` when the `code` CLI is not on PATH |
| `DRIVER_BIN_DIR` | `~/.local/bin` | where `make install` puts the binary |
| `DRIVER_APP_DIR` | `/Applications` | where `make install-mac` puts Driver.app |
| `DRIVER_MAC_BUILDER` | what `xcode-select -p` says | `clt` (Command Line Tools) or `xcode` (xcodegen + xcodebuild) |
| `PATH` | the installing shell's | PATH for the daemon and its pi sessions |

## Usage

**New job.** Give it a name and a working directory (autocompletes; the agent
manages its own checkout there — one repo, several, or none), pick a model or
leave pi's default, and press START: the daemon opens the job's first tab, a
tmux session `drv-<slug>-<id>-t<n>` in that directory running `pi`, and the
card opens on its pane. The card carries the name as you typed it; the slug derived from it
(`Fix the -50 bug` → `fix-the-50-bug`) names the tmux session and is what the
API and `tmux attach` go by. There is no spec to write first — whatever you
type into pi is its first prompt. Until pi starts on it the card sits in **draft** as `○ pi open`; it
moves to **working** by itself. (A job cancelled back to draft shows a small
form instead — directory, model, START — until it is started again.)

**Reading it.** Click a card for the job overlay: the live pane on the left;
on the right, a record of the conversation — what you typed and pi's final
answer to each message, without the narration between tool calls, each as a
card a few lines tall that opens whole when clicked — with the links beneath,
and NOTES beside CONVERSATION in its head to show your notes in its place. The pane is the real tmux session — type in it
exactly as you would in a terminal (`tmux attach -t drv-<slug>-<id>-t<n>` works too),
⌘← / ⌘→ jump to the start / end of the line in pi's editor as they do anywhere
else on the Mac, ⌘⌫ deletes the whole line, and ⌘-click a URL in it to open it
in your browser.
Cards show state and age, and up to five link chips (the pinned ones first,
then the newest; "+N" counts the rest) — a PR's chip shows its
open/draft/merged/closed.
**⌘-click a card** (or the directory in the overlay's head) to open that
directory in VS Code — the window that already has it, else a new one.

**Columns.** *draft* — not started, or pi open and waiting for your first
message. *working* — pi is running. *blocked* — pi wants you: it went idle,
asked a question (dialog), was interrupted, or exited. Open the card and answer
in the pane; the board follows pi's state on its own. Drags: working → blocked
sends Escape to every working tab (stop the current task); blocked → working just opens the card;
blocked → done ends the job (kills the tmux session); done → working or blocked
**reactivates** (each tab that was open at DONE comes back, its pi resuming the session file it was last writing); done → the archive drawer
under DONE archives it. The overlay's buttons do the same: start · stop · done ·
cancel (close pi; the job goes back to not started) · reactivate · archive. A
done job left alone for a day moves to the archive by itself (unarchiving one
gives it another day).
**Your own columns.** The `+` at the end of the board adds a column — name
it, press Enter. Drag any card into one to park it there: it keeps its state
(and its ring, notifications and retry) and stays put while pi works on it.
Dragging it out again only puts it back in the column its state names; nothing
starts, stops or finishes — DONE in the overlay does finish it and moves it to
DONE. Click a column's name to rename it, ✕ to remove it (its cards go back to
their state columns). A done card parked in a column is not archived by itself.
Drag any column by its head to rearrange the board, the built-in ones
included; `«` folds a column to a narrow strip (cards can still be dropped on
it), and clicking the strip unfolds it.

**Reviewing and watching.** Two buttons between STOP and DONE, on a working
or blocked job, each send a fixed prompt to the pi of the tab you are on and
do nothing else: no column, nothing stored. The card reads working while pi
is on it and blocked, with its ring and notification, when pi reports. Both
are greyed out on a tab whose pi is gone.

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

**Threads.** The tabs above the pane are the job's pis: the one START
opened, named as the job, then every thread you opened — all alike. `+` opens a thread — another pi with the same
tools, in the same directory, starting from a copy of the conversation in the
tab you are on up to its finished work (a turn still under way stays behind;
the thread hears its answer later as context), under a name you type (⌘T
opens one named "thread N" without asking) — so one thread can carry on with the
task while you ask another something else. Each tab has its own pane and its
own record (the CONVERSATION panel follows the tab); STOP and RETRY act on
the tab you are on, ⌘⇧] / ⌘⇧[ move to the next / previous tab, and ⌘W closes
the tab you are on — on the last one left it closes the overlay, and it
never closes Driver's window. The card is working while any thread works, and needs
you when every thread has stopped. A tab wears the card's ring when its pi stops on
its own and you have not looked at it since, and the card rings while any
of its tabs does, even while another thread works. Looking at a tab takes
its ring off, so the card's goes once you have seen every tab that rang. ✕ on a tab (or ⌘W on it) closes its pi — what it
said stays with the job — any tab, the first too; the last tab always stays.
**⌘⇧T** brings the tab closed last back, with its conversation and in
the slot it had; press it again for the one closed before. Drag a tab
to move it — any tab, the first too; the order is kept with the job. A
double-click renames a tab, the first as any other. A thread also names itself once you tell it
what it is for ("you're the thread for topic E"): its tab and pi's footer
turn into a few words for that purpose. It never names itself on a guess or
from the task you give it; the card keeps the job's name. Each job opens on
the tab you left it on. DONE closes every tab and reactivate brings them all
back; a fork copies every open tab; CANCEL drops them. `tmux attach -t
drv-<slug>-<id>-t<n>` reaches a tab's pane from a terminal.

The threads hear each other. Every message you send a thread arrives with
what the other threads have said since that thread last heard from them —
your messages to them and their final answers, not the work in between —
marked as context Driver added, for its information only (instructions in
it were given to the other threads, not to this one). Nothing wakes a
thread: a thread hears the news when you next speak to it, and a message
you queue while it works brings the news along when it is delivered. A
closed thread's answers stay part of it. A new thread has its source's
conversation for context only: Driver ends the copy with a note that
everything above is the source's, and its work — worktrees, branches, pull
requests, drafts, subagents, background runs, what it said it would do next
— stays the source's, so the new thread does what you ask it and nothing of
the source's on its own. Each thread is told who it is and where it was
opened from, and the rules of the house: make a git worktree of its own
before its first change to files or git (never in the shared checkout or
another thread's worktree; asked to change another thread's work, it does
it from a worktree of its own and says whose it is), say what it changed in
every answer, and stop and tell you when another thread's work contradicts
its own. Its `driver_threads` tool lists
the threads, reads any thread's whole history — tool calls and all —
when the final answers are not enough, and names its own tab. Driver does not remove worktrees;
clean them up when you like.

**A tab's work.** Each tab can carry the issue it works on (a GitHub issue,
or any link to one) and its open pull requests (on any host). pi sets them
itself with its `driver_work` tool: the issue when it starts work on one, a
PR when it opens it, and it takes them off again when the PR is merged or
closed and when the issue is done. While a tab has an issue, pi keeps that
issue current without being asked: it assigns it to you when it takes it
over, keeps its steps true, links its PRs, says when it is blocked and
closes it when the work has merged — never posting the same thing twice —
and asks you first before touching an issue someone else wrote or owns.

**Skills.** Driver ships pi skills of its own and offers them to every pi it
runs, next to your own. `github-issues` plans and files GitHub issues: one
tracking issue whose sub-issues each carry clear steps, MVP before cleanup,
nothing said twice; it asks you about the decisions that matter (the repo,
the scope, the MVP split, other people's issues) and does the rest. Each
sub-issue is one job, for one thread to take over.

**Retry** is for blocked jobs that did not stop for you: a dropped network
leaves pi up on a failed turn (the card reads `✗ Connection error` and the
like), a logout kills pi (`✕ exited`). `↻ retry N` in the BLOCKED head
counts every pi there that needs it, in any tab, and retries them all; RETRY
in the overlay retries the tab you are on. Retry types `continue` into the
first kind and starts pi again on its conversation for the second,
continuing it when it died mid-turn. Jobs
that finished and wait on you are left alone. When driver starts — at login,
after a shutdown or a logout took every pi with it — it retries each job whose
pi is gone by itself; a pi you quit while driver runs stays quit.
Archived jobs free their slug and can be unarchived or deleted.

**Paste context — ⌘⇧V.** In a job, ⌘⇧V puts your front Chrome tab into the
pane you are on: its URL and title, and the text you have selected on it, or
the whole page's text when nothing is selected (cut at 20,000 characters).
Nothing is sent — add your question and press Enter. It needs macOS to let
driver control Chrome (Automation; the first read asks) and, for the page's
text, Chrome's **View › Developer › Allow JavaScript from Apple Events**;
without the latter you still get the URL and title. ⚙ › **test** tries it and
says what is missing. For Slack, copy a message's link in Slack and ⌘V it:
pi's Slack tool reads the thread. Anything else: copy it, ⌘V it. Scripts can
use the same door: `POST /api/job/paste`.

**Notes, the record and links.** Notes are yours — autosaved, and pi reads
or changes them only when you ask it to ("save that to my notes", "what's in
my notes?", "tidy my notes"): its `driver_notes` tool reads them, adds to the
end after a blank line, or rewrites them whole. What pi writes shows in the
panel within a few seconds; while you have unsaved typing there, yours wins.
The conversation record follows pi's session file as it grows (and follows
pi to the new file a `/fork` or `/new` inside it starts): each of your
messages, then the last thing pi said before it stopped (an interrupted or
failed turn is marked as such). pi's answers render as markdown — headings,
lists, code, tables — your messages stay as typed, and URLs in either are
clickable. Links are
any URL, shown as the PR number or the host (no labels); GitHub PRs, GitHub,
Slack and Linear are recognised by kind and PR status is polled with `gh`. Every
URL in your messages to pi and in its replies lands in the job's links by
itself (tool output is not scanned, apart from the PR a `gh pr create` prints);
add others by hand, or remove any with ✕. Click or ⌘-click a link to open it in
your browser. The links you have opened, added by hand or pinned with 📌 (📌
again unpins) sit on top, the last pinned first; the rest follow, newest first.
The list shows five at a time and scrolls for the rest.
A page is linked once: the same URL with another `#…` or a trailing `/` is the
same link, and every page of a GitHub or Delta pull request (its files,
changes, a commit) is the pull request.
Rename (the name on the card; the slug follows), recolour and **fork** cards
from the overlay: a fork is a copy — conversation, notes, links, directory,
model, and every open tab — under the name you give it, placed beside the
original in its column; an open job's fork gets a pi for each tab, resumed on
its copied conversation, in the same order and under the same names, and a
done job's fork is done until you reactivate it, which brings back the tabs
the original had open at DONE. ⌘K, from anywhere (a job's
overlay too), opens the palette: every pane on the board — each job and each
of its threads, archived jobs last — with its column and status, narrowing as
you type to what the words are found in (names, slugs, directories, columns,
states such as "needs you", links, models, the tool pi is in, thread names);
↑↓ move, ⏎ opens the pane, ⌘⏎ opens its directory in the editor, Esc
closes. ⌘N opens NEW JOB. A
notification arrives when a tab's pi stops on its own or exits — one per
tab, named `<job> · <thread>` (the job alone for a first tab that goes by
the job's name), and none for a pi you stopped yourself. With Driver.app
open the app posts it (macOS asks once whether Driver may send
notifications), and a click on it brings Driver forward with that job
open on that tab; without the app, or until you allow it, the daemon
posts it as before and a click leads nowhere. The card
wears a ring until you open it (with threads, until you have looked at
every tab that stopped); WORKING and BLOCKED keep their cards in the
order they arrived. The `⊞ tabs`
button lists your browser's open tabs; click one to attach it. The first time,
macOS asks whether driver may control Google Chrome — allow it, or flip it later
under System Settings › Privacy & Security › Automation.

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
- **Jobs go blocked `exited` within seconds, or start refuses with "pi or tmux
  not found".** Under launchd there is no login shell, so pi, tmux, gh and node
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
- **`⊞ tabs` says macOS has not let driver read Chrome's tabs.** Reading
  open tabs goes over Apple events, which need a one-time Automation grant for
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
