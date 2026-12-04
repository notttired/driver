# driver web API — wire contract

Every endpoint is served by `driver serve` on `http://127.0.0.1:7781` (loopback
only). JSON in, JSON out. Any non-2xx answer is `{"error": "<sentence>"}`; action
endpoints answer `{"ok": true}` on success. Validation refusals are **409**,
unknown slug or thread **404**, bad input **400**, wrong method **405**. Times are **unix
seconds** unless a key says `_ms`. Keys marked `?` are omitted when empty/absent
(Go `omitempty`); everything else is always present.

The SPA (`web/_ui`) and the Go handlers (`internal/api`) must agree with this
file; change all three together.

## Health

`GET /api/health` → `{"ok": true, "pid": N, "version": "<string>", "contract": 2}`

## Board

`GET /api/board?project=<slug>` → `webBoard`: a tab for every open project, and
the cards of the project named. A `project` that is absent, unknown or closed
answers the first open project's cards; `project` says whose they are.

```ts
type WebBoard = {
  daemon: { pid: number; started_at: number; last_tick: number; live: number; last_error?: string };
  daemon_ok: boolean;          // last_tick within 10s
  projects: WebProject[];      // never null; the open projects, in tab order
  project: string;             // the slug of the project whose cards, lanes and columns follow; '' when no project is open
  threads: WebCard[];          // never null; that project's cards, column by column; its archived cards ride last (archived: true), the one archived last first
  lanes: WebLane[];            // never null; that project's own columns
  columns: string[];           // never null; every column key of that project — draft|working|blocked|done|lane:<id> — in display order
  closed: number;              // how many projects are closed
  contract: number;            // 2
  operator: string;            // DRIVER_OPERATOR / $USER
  default_dir: string;         // DRIVER_DEFAULT_DIR / $HOME — seed for a new project's folder
};

type WebProject = {
  slug: string;
  name: string;                // what the tab says
  label?: string;              // a few words of your own beside the name
  color?: string;              // '' | red blue green yellow purple orange pink cyan; a card with no colour of its own wears it
  dir: string;                 // the folder every thread of the project works in
  model?: string;              // the model a thread runs on unless it names its own
  has_notes: boolean;
  counts: { draft: number; working: number; blocked: number; done: number };
                               // its cards by the state column they sit in; cards parked in a
                               // column of your own and archived cards are left out
  attention?: boolean;         // one of its cards rings
};

type WebCard = {
  id: number;                  // the thread's id
  name: string;
  state: 'draft' | 'working' | 'blocked' | 'done';   // the DISPLAY state (stored '' and 'ready' → 'draft')
  opened: boolean;             // it has, or had, a pi: false only for a draft that is not started (cancelled)
  outcome?: string;            // done only: 'accepted'
  live: boolean;               // tmux session exists and its pane is not dead
  pi?: { state: string; tool?: string; reason?: string; error?: string; ts: number };
                               // state: starting|ready|working|idle|dialog|aborted|exited|silent
                               // ready = pi at its prompt, nothing sent yet: a draft whose pane
                               // exists. A draft that is not started, a done card and an
                               // archived one have no pi at all.
                               // reason: why the board calls it blocked (same vocabulary)
                               // error: blocked only — pi's last turn ended in this error
                               // (it gave up after its own retries: "Connection error." …)
  model?: string;              // its own model; absent = the project's
  color?: string;              // its own colour; absent = the project's
  started_at?: number;
  finished_at?: number;
  mtime: number;               // updated_at, for the age label
  archived?: boolean;
  attention?: boolean;         // turned blocked on its own and not opened since (the card's ring)
  retryable?: boolean;         // blocked, and its pi exited or failed its last turn: /api/retry
  lane?: number;               // the lane the board shows it in (WebLane.id); absent = the column its state names
  issue?: string;              // the issue the thread works on (any link), set by its pi
  prs?: string[];              // its open pull requests (any host), set by its pi
  from?: number;               // the thread it was forked from
};

type WebLane = { id: number; name: string };
```

A **project** is a folder, a default model, notes and a board of its own; it
has no state. A **thread** is one pi working in its project's folder, shown as
a card. Every request that acts on a thread names its project and the thread:
`"slug"` and `"thread"` (or `"id"`, or `?thread=`). A thread of another
project is 404 `"no such thread"`; no thread at all is 400.

Within one column the array order IS the column order (see `/api/reorder`).
Every column reads in arrival order: a card the daemon moves there (pi
starting, going quiet, picking the conversation back up, exiting), a new
thread, a cross-column drag, done, cancel and a reactivation each land at the
end; a same-column drag sets the order explicitly and is kept.

A **lane** is a column of your own, on one project. A card with `lane` set is
shown there instead of in its state's column, whatever its state is or
becomes; it keeps its `state`, `pi`, `attention` and `retryable` as before,
and the daemon leaves it there (the day-old-done sweep skips it). DONE takes
it out of the lane (last in DONE). `/api/reorder` with `"lane:<id>"` sets its
order.

`columns` is the order the board lays every column of the project out in,
state columns and lanes alike; `/api/columns` sets it. A new lane goes last.

`attention` comes on when the daemon writes `blocked` for a thread that was
not blocked and the reason is not `aborted` (Escape in the pane, STOP, the
working → blocked drag — interrupts you sent yourself), after the same
one-tick hold as the state; it goes off when the thread leaves `blocked` or
when you open its card (`/api/job/seen`). A project's `attention` is on while
any of its cards' is.

## Projects

`POST /api/project` `{"op", …}` → `{"ok": true, "slug": "<the project's slug now>"}`
(`order` answers `{"ok": true}`).

| op | request | effect | refusals (409) |
|---|---|---|---|
| `create` | `"name"?`, `"dir"?`, `"model"?`, `"like"?` | a new project, the last tab, with no threads. `name` is whitespace-collapsed, ≤ 200 characters; none = "project N". Its slug is made from the name (below), with `-2`, `-3`… when taken. Empty `dir` → `default_dir`. `like` names the project whose columns, and their order, it copies as its own | dir not an existing directory · long name (400) · unknown `like` (404) |
| `edit` | `"slug"`, any of `"name"`, `"label"`, `"color"`, `"model"` | changes the keys given and leaves the rest. A new name moves the slug with it, and renames the live tmux sessions; `label` is whitespace-collapsed, ≤ 40 characters, `""` clears it; `color` `""` clears it | empty name · long name or label, unknown colour (400) |
| `order` | `"order": string[]` | the tabs' order, by slug; unknown slugs are dropped, projects left out follow in the order they had | — |
| `close` | `"slug"` | the pi of every thread that has one is closed (session killed) and the project leaves the tab row. Its cards keep their states and columns | already closed · the last open project |
| `reopen` | `"slug"?` | that project, or with no slug the one closed last, is a tab again where it was, with the same cards in the same columns; every thread that had a pi gets it back on its conversation — continuing the turn it was cut off in when it was working, else at its prompt | not closed · no project is closed |
| `delete` | `"slug"` | a closed project goes for good: its threads, columns, notes and its folder under `<home>/jobs`. The folder it worked in is not touched | open |

Slugs: lowercase, `[a-z0-9]` kept, every other run one dash, ends trimmed, at
most 64 characters (`^[a-z0-9][a-z0-9-]{0,63}$`), unique among projects.

## Threads

Request `{"slug": string, "thread": number}` unless noted.

| route | effect | refusals (409) |
|---|---|---|
| `POST /api/job/thread` | `{"slug", "op": "new", "name"?, "model"?}` → `{"ok": true, "thread": WebCard}`: a blank thread — a pi at its prompt in a tmux session of its own (`drv-<slug>-<project id>-t<thread id>`), in the project's folder, on `model` or else the project's — as a draft, last in DRAFT, until pi runs on its first message. `{"slug", "op": "fork", "id", "name"?}` → the same: a copy of thread `id` — its conversation up to its finished work (the session file copied under a fresh session id, `parentSession` naming the original's), ending with a note that the work above is the source's; its model and colour — with a pi of its own on it, waiting on you (a draft when the source had said nothing). The card goes right after its source when they share a column (a parked source's fork is parked with it), else last in its own. With no `name` a thread is "thread N", N counting every thread the project has had. `{"slug", "op": "rename", "id", "name"}`. `{"slug", "op": "model", "id", "model"}`: the model a thread that is not started will run on. Names are whitespace-collapsed, 1–60 characters. `new` and `fork` answer after the session is up | project closed · dir gone · pi or tmux not found · tmux failure · empty name (rename) · model of a thread that is open (text) · long name (400) · unknown thread (404) |
| `POST /api/queue` | **start** a draft that is not started: a tmux session + pi at its prompt on a fresh conversation (the one it had before it was cancelled is kept beside it as `session-<time>.jsonl`); stored `ready`, still `draft` on the board until pi runs on the first message; answers after the session is up | already open · not a draft · archived · project closed · dir missing/not a directory · pi or tmux not found · tmux failure (text) |
| `POST /api/stop` | send Escape to the thread's pane (the working → blocked drag); no state write | no live session |
| `POST /api/done` | kill its session, state done (allowed for an open, unbriefed draft), last in DONE; a card parked in a lane leaves it. The project's other threads are not touched | not started · done · archived |
| `POST /api/kill` | kill its session, back to not started ("cancel"), last in DRAFT | not started · archived |
| `POST /api/reactivate` | relaunch pi on the thread's session file, at its prompt; state working, last in WORKING | not done · archived · project closed · dir gone |
| `POST /api/retry` | for a waiting thread whose pi gave up or died: pi up and its last turn failed → `continue` + Enter typed into the pane (the tick moves the card when pi starts on it); pi exited (dead pane, or no session at all) → pi started again in a fresh tmux session on the thread's current session file, with `continue` as its first prompt when the turn it died in was unfinished (failed, or cut off before pi answered) — state working, last in WORKING — and otherwise at its prompt, still blocked | not waiting · nothing to retry (its pi is up and its last turn did not fail) · project closed · dir gone · pi or tmux not found · tmux failure (text) |
| `POST /api/archive` | into the project's archive drawer; the daemon also archives every thread of an open project that has been done, untouched, for 24h | not done · live session |
| `POST /api/unarchive` | back to DONE, last | not archived |
| `POST /api/delete` | delete forever; removes the thread's dir | not archived |
| `POST /api/review` | the review prompt goes to the thread's pi, pasted into its pane (one bracketed paste, then Enter): it is to spawn the `ae-deep-reviewer` subagent on its work and report the findings. Nothing else changes: no column, no state write | no live pane (text) |
| `POST /api/watch` | as `/api/review`, with the watch prompt: the thread's pi is to get the work merged, fixing failing checks, review comments and conflicts itself and asking only about critical design decisions, then follow the deploy and watch it for 30 minutes | no live pane (text) |
| `POST /api/reorder` | `{"slug", "column": "draft\|working\|blocked\|done\|lane:<id>", "threads": number[]}` — the column's full intended order on that project; ids the board no longer shows in that column are dropped silently | unknown column |
| `POST /api/columns` | `{"slug", "columns": string[]}` — the project's full column order; unknown keys are dropped, columns left out go last | — |
| `POST /api/lanes` | `{"slug", "op": "add", "name"}` → `{"ok": true, "lane": WebLane}`: a new lane on the project, after its last; `{"slug", "op": "rename", "id", "name"}` → `{"ok": true}`; `{"slug", "op": "remove", "id"}` → `{"ok": true}`: the lane goes, its cards go back to the end of the columns their states name. Names are whitespace-collapsed, 1–40 characters | empty or long name (400) · unknown lane, or another project's (404) |
| `POST /api/job/lane` | `{"slug", "thread", "lane": number}` — park the card in that lane, last; `0` returns it to the end of the column its state names. No state change; allowed in every state | archived · unknown lane, or another project's (404) |
| `POST /api/job/color` | `{"slug", "thread", "color"}`: the card's own colour; `""` clears it (the card wears the project's); allowed in every state | archived · unknown colour (400) |
| `POST /api/job/paste` | `{"slug", "thread", "text"}` — text into the thread's pi editor as one bracketed paste, nothing sent; ≤ 64000 characters | no live pane · nothing to paste (text) · too long (400) |
| `POST /api/job/seen` | you are looking at that card: clears its `attention` (the overlay posts it for the card in view; the card's age is left alone) | — |
| `GET /api/job/threads` | `?job_dir=<dir>` (a pi's `DRIVER_JOB_DIR`: its thread's dir) → `{"self": number, "threads": [{"id", "name", "state"}]}` — the project's threads oldest first, done and archived ones included, `state` ∈ working \| waiting \| exited \| not started \| done \| archived; `self` is the asking pi's thread. pi's way in | unknown dir (404) |
| `POST /api/job/threads/update` | `{"job_dir", "seen": string[]}` → `{"text": string, "carried": [{"thread", "entry"}], "peers": number, "self": {"id", "name", "from"?}}`: what the project's other threads said that the asking pi has not seen — every message of yours to them and their final answers whose entry id is not in `seen`, as text for the model (`""` when nothing is new), the (thread, entry) pairs it carries, how many other threads the project has (done and archived ones included), who is asking: its thread's id and name, and the name of the thread it was forked from; and that thread's work, `"issue": string` and `"prs": string[]`. A thread that was not forked is not sent what was said before it was opened; its first update names instead the open threads that were there before it, one line each (name, state, issue, open PRs), carried as the pair (its own id, `"driver-roster"`). The extension calls it with every message of yours (docs/DESIGN.md "Threads: shared context") | unknown dir (404) |
| `GET /api/job/threads/history` | `?job_dir=<dir>&thread=<id>` → `{"text": string}`: that thread's whole conversation — every message, tool call and result, results cut to 2000 characters | unknown dir or thread (404) · bad thread (400) |
| `POST /api/job/threads/work` | `{"job_dir", "op", "url"?}` → `{"ok": true, "issue": string, "prs": string[]}`: the asking pi's thread's work. `op` show reads it; issue sets the issue to `url` (any http(s) link, in its page's form; empty clears it); add_pr adds an open pull request (a PR's sub-pages are the PR; once each, in the order added); remove_pr removes one. The extension's `driver_work` tool | not one of this thread's PRs (text) · not an http(s) link · bad op (400) · unknown dir (404) |
| `POST /api/job/threads/rename` | `{"job_dir", "name"}` → `{"ok": true, "name": string, "pi_name": string}`: the asking pi's thread takes the name, whitespace-collapsed, 1–60 characters, as `/api/job/thread` `rename`; `pi_name` is the name pi's session goes by, "<project> · <thread>". The extension calls it when the operator has told the thread what it is for | empty name (text) · long name (400) · unknown dir (404) |
| `GET /api/notices` | → `{"notices": [{"slug", "thread", "title", "body"}]}`: held open until a thread's pi stops on its own or exits (`slug` its project, `thread` its id; `title` is `<project> · <thread>`, the project alone for a thread named as it, `body` the reason), or for 25 s, when it answers an empty list. Driver.app keeps one open and posts what it hears as its own notifications; while a request is waiting the daemon posts no banner itself | — |
| `GET /api/context/browser` | → `{"url", "title", "text", "selected": boolean, "prompt"}`: the browser's (`DRIVER_BROWSER`) front tab — URL, title and the selected text, else the page's text (empty when the browser does not let Apple events run JavaScript) — and `prompt`, how it reads as a paste ("Context from my browser — …", text cut at 20000 characters). ⌘⇧V fetches this and posts it to `/api/job/paste` | browser not running · no front window · not a web page (text, 409) · Automation not granted (409, names the pane) |
| `GET /api/settings` | → `{"version", "binary", "home", "browser", "serve"}`: the install, for ⚙ | — |
| `POST /api/settings/probe` | `{"what": "folders"}` → `{"folders": [{"name", "state": ok \| denied \| missing}]}`: the daemon reads the Desktop, Documents and Downloads folders, so the prompts macOS puts up are driver's, now (the call waits on them). `{"what": "browser"}` → `{"ok": true, "title", "url", "text": boolean, "selected"}` or `{"ok": false, "error"}` | unknown what (400) |
| `POST /api/settings/open` | `{"pane": "full-disk-access" \| "files" \| "automation" \| "binary"}`: System Settings on that Privacy & Security pane; `binary` shows the installed driver in the Finder | unknown pane (400) |
| `GET /api/job/notes` | `?slug=<slug>` or `?job_dir=<dir>` → `{"text": string}`: the project's notes. `job_dir` is pi's way in (`DRIVER_JOB_DIR`; the project one of whose threads keeps its session files there, whatever it was renamed to); the notes panel polls by slug | unknown project (404) |
| `POST /api/job/notes` | `{"slug" or "job_dir", "text", "op"?}`; `op` absent or `"replace"`: full replace; `"append"`: `text` added at the end after a blank line (the text alone when the notes are empty) | > 64000 runes · nothing to add (400) · unknown op (400) |
| `POST /api/job/open` | `{"slug"}`: open the project's folder in the editor: `DRIVER_EDITOR` with the dir appended, else `code <dir>`, else `open -b com.microsoft.VSCode <dir>` (⌘-click on a card); no state write | dir missing/not a directory · the editor command failed (its first output line) · it did not return within 15s |

`/api/job/thread` `new` and `fork`, `/api/queue`, `/api/reactivate` and
`/api/project` `reopen` can take seconds (tmux + pi startup). The client uses
a longer timeout for them; a client-side timeout is not a failed start.

There is no spec anywhere in the API: a thread is briefed in its pane.

`GET /api/dirs?q=<path prefix>` → `{"dirs": string[]}` — directory autocomplete:
expands a leading `~`, lists subdirectories of the typed path's parent whose
names start with the last path component, absolute, sorted, max 50, hidden dirs
only when the typed component starts with `.`. Empty `q` lists `default_dir`'s
subdirectories.

`GET /api/models` → `{"models": [{"provider": string, "id": string}], "default": string}`
— parsed from `pi --list-models` (cached 10 minutes; `?refresh=1` re-runs it).
`default` is the `defaultModel` in `~/.pi/agent/settings.json` when readable.

## Conversation

`GET /api/job/conversation?slug=<slug>&thread=<id>` → `WebConversation` — the overlay's
record of the thread: your messages and pi's final answer to each
(docs/DESIGN.md "Conversation record"). Derived on each request from the thread's
current session file — the one pi is writing; the daemon follows pi to the new
file a `/fork` or `/new` inside it starts (docs/DESIGN.md "State derivation") —
cached on the file's path, size and mtime; a thread with no session yet answers an
empty record. 404 for an unknown slug or thread.

```ts
type WebConversation = {
  messages: WebMessage[];      // never null, in conversation order
  pending: boolean;            // the last turn still awaits pi's final answer
  rev: string;                 // changes when the record does; equal revs are equal records
};

type WebMessage = {
  role: 'user' | 'assistant';
  text: string;                // text blocks newline-joined; '' for an interrupted turn that said nothing
  ts?: number;                 // the entry's time
  end?: 'length' | 'aborted' | 'error' | string;   // assistant only; absent when pi stopped by itself
  error?: string;              // end === 'error': pi's errorMessage
};
```

## Terminal

`GET /api/term?slug=<slug>&thread=<id>` — websocket upgrade onto that thread's pane. 404 `{"error":"no such thread"}` /
409 `{"error":"no live session"}` as plain HTTP before upgrading when there is
nothing to attach to. After upgrade:

- **client → server**: binary frames = raw input bytes for the pty; text frames =
  JSON `{"type":"resize","cols":N,"rows":N}` (send one immediately after open).
- **server → client**: binary frames = pty output bytes; text frames = JSON
  `{"type":"exit","code":N}` right before the server closes (the attach process
  ended: session killed or detached).

The server runs `tmux attach-session -t <session>` on a pty per socket;
closing the socket ends the attach. Many sockets per thread are fine.

## Static

`/` and `/assets/*` serve the embedded SPA (`web/_ui/dist`); `/assets/*` is
immutable-cached, everything else `no-cache`. Hash routing (`#/`) means no SPA
fallback is needed.
