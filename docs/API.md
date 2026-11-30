# driver web API — wire contract

Every endpoint is served by `driver serve` on `http://127.0.0.1:7781` (loopback
only). JSON in, JSON out. Any non-2xx answer is `{"error": "<sentence>"}`; action
endpoints answer `{"ok": true}` on success. Validation refusals are **409**,
unknown slug **404**, bad input **400**, wrong method **405**. Times are **unix
seconds** unless a key says `_ms`. Keys marked `?` are omitted when empty/absent
(Go `omitempty`); everything else is always present.

The SPA (`web/_ui`) and the Go handlers (`internal/api`) must agree with this
file; change all three together.

## Health

`GET /api/health` → `{"ok": true, "pid": N, "version": "<string>", "contract": 1}`

## Board

`GET /api/board` → `webBoard`

```ts
type WebBoard = {
  daemon: { pid: number; started_at: number; last_tick: number; live: number; last_error?: string };
  daemon_ok: boolean;          // last_tick within 10s
  jobs: WebJob[];              // never null; archived jobs ride in the same array (archived: true)
  lanes: WebLane[];            // never null; your own columns
  columns: string[];           // never null; every column key — draft|working|blocked|done|lane:<id> — in display order
  contract: number;            // 1
  operator: string;            // DRIVER_OPERATOR / $USER
  default_dir: string;         // DRIVER_DEFAULT_DIR / $HOME — seed for a new job's dir
};

type WebJob = {
  slug: string;                // active jobs: the slug. archived: the archive name "<slug>-<id>"
  display_slug?: string;       // archived only: the original slug
  name?: string;               // the name you typed; the UI shows it instead of the slug when set
  dir: string;                 // working directory ('' on a fresh draft)
  model?: string;
  color?: string;              // '' | red blue green yellow purple orange pink cyan
  state: 'draft' | 'working' | 'blocked' | 'done';   // the DISPLAY state (stored '' → 'draft')
  outcome?: string;            // done only: 'accepted'
  live: boolean;               // tmux session exists and its pane is not dead
  pi?: { state: string; tool?: string; reason?: string; error?: string; ts: number };
                               // state: starting|ready|working|idle|dialog|aborted|exited|silent
                               // ready = pi at its prompt, nothing sent yet: a draft whose pane
                               // exists. A not-started draft has no pi at all.
                               // reason: why the board calls it blocked (same vocabulary)
                               // error: blocked only — pi's last turn ended in this error
                               // (it gave up after its own retries: "Connection error." …)
  has_notes: boolean;
  links?: WebLink[];           // in display order (below)
  started_at?: number;
  finished_at?: number;
  mtime: number;               // updated_at, for the age label
  archived?: boolean;
  reactivatable?: boolean;     // done and not archived
  attention?: boolean;         // turned blocked on its own and not opened since, or one of its tabs rings (the card's ring)
  retryable?: boolean;         // blocked, and one of its tabs' pis exited or failed its last turn: /api/retry
  lane?: number;               // the lane the board shows it in (WebLane.id); absent = the column its state names
  threads?: WebThread[];       // open jobs: the open tabs, in the order you put them — until you move one, in the order they were opened, the first (opened by start) named as the job
};

type WebThread = {
  id: number;                  // the thread's id
  name: string;
  live: boolean;
  pi?: { state: string; tool?: string; reason?: string; error?: string; ts: number };   // as WebJob.pi, for this pi alone
  retryable?: boolean;         // its pi exited or its last turn failed: /api/job/thread retry
  started_at?: number;
  attention?: boolean;         // its pi stopped on its own and the tab has not been looked at since (the tab's ring)
  issue?: string;              // the issue the tab works on (any link), set by its pi
  prs?: string[];              // its open pull requests (any host), set by its pi
};

type WebLane = { id: number; name: string };

type WebLink = {
  id: number;
  kind: 'github_pr' | 'github' | 'slack' | 'linear' | 'url';
  url: string;                 // no label: the UI shows "#N" for a PR, else the host
                               // in its page's form: no #fragment or trailing slash, a PR's sub-pages are the PR
  status?: 'open' | 'draft' | 'merged' | 'closed';   // github_pr only, '' until first poll
  status_at?: number;
  mentions: number;            // messages that carry the URL, yours and pi's (a link added by hand counts one)
  yours?: boolean;             // you mentioned it in a message or added it by hand
  pinned_at?: number;          // you opened it, pinned it or added it by hand (unix seconds); `unpin` clears it
};
```

A job's `state` and `pi` fold its threads together: working while any pi
works, else blocked when any pi waits (the first such pi's reading is the
card's), else ready. Wherever a request names a tab (`"thread"`, `"id"`,
`?thread=`), 0 or none is the tab the job shows when none is named: its first
open tab, else (a done job) the first tab DONE recorded, else the tab closed
last; a job with no tab at all is a refusal (409).

A job's links come in display order: the pinned ones (`pinned_at`), the last
pinned first, then the rest, newest first.

Within one display state the array order IS the column order (see `/api/reorder`).
WORKING and BLOCKED read in arrival order: a job the daemon moves there (pi
starting, going quiet, picking the conversation back up, exiting), a cross-column
drag and a reactivation each land at the end; a same-column drag sets the order
explicitly and is kept. DRAFT and DONE list manually ordered jobs after the
unlisted ones (alphabetical).

A **lane** is a column of your own. A job with `lane` set is shown there
instead of in its state's column, whatever its state is or becomes; it keeps
its `state`, `pi`, `attention` and `retryable` as before, and the daemon
leaves it there (the day-old-done sweep skips it). DONE takes it out of the
lane (last in DONE). A lane reads in arrival order like WORKING and BLOCKED;
`/api/reorder` with `"lane:<id>"` sets it.

`columns` is the order the board lays every column out in, state columns
and lanes alike; `/api/columns` sets it. A new lane goes last.

`attention` comes on when the daemon writes `blocked` for a job that was not
blocked and the reason is not `aborted` (Escape in the pane, STOP, the working →
blocked drag — interrupts you sent yourself); it goes off when the job leaves
`blocked` or when you open it (`/api/job/seen`). A tab's `attention` works
the same way for its pi alone, with the same one-tick hold as the card's
state: on when that pi stops on its own, off when it works again or you
look at the tab. The job's `attention` is also on while any tab's is.

## Actions (request `{"slug": string}` unless noted)

| route | effect | refusals (409) |
|---|---|---|
| `POST /api/queue` | **start**: open the tmux session + pi at its prompt (stored `ready`, still `draft` on the board until pi runs on the first message); answers after the session is up | already open · not a draft · dir missing/not a directory · pi or tmux not found · tmux failure (text) |
| `POST /api/stop` | send Escape to every tab whose pi reads working (the working → blocked drag); no state write | not working/blocked · no working tab · no live session |
| `POST /api/done` | kill session, state done (allowed for an open, unbriefed draft); a job parked in a lane leaves it, last in DONE | not started · done |
| `POST /api/kill` | kill session, back to not started ("cancel") | not started |
| `POST /api/reactivate` | relaunch pi on the same session file, state working, last in WORKING; every tab that was open at DONE comes back too, its pi on its own session file | not done · archived · dir gone |
| `POST /api/retry` | every tab of a blocked job whose pi gave up or died, each as `/api/job/thread` `retry`: pi up and its last turn failed → `continue` + Enter typed into the pane (the tick moves the card when pi starts on it); pi exited (dead pane, or no session at all) → pi started again in a fresh tmux session on the tab's current session file, with `continue` as its first prompt when the turn it died in was unfinished (failed, or cut off before pi answered) — state working, last in WORKING — and otherwise at its prompt, still blocked | not blocked · nothing to retry (no tab's pi exited or failed its last turn at its prompt) · dir gone · pi or tmux not found · tmux failure (text) |
| `POST /api/archive` | archive (slug freed); the daemon also archives every done job untouched for 24h by itself | not done · live session |
| `POST /api/review` | `{"slug", "thread"?: number}`: the review prompt goes to that tab's pi, pasted into its pane (one bracketed paste, then Enter): it is to spawn the `ae-deep-reviewer` subagent on its work and report the findings. Nothing else changes: no column, no state write | no live pane (text) · unknown thread (404) |
| `POST /api/watch` | `{"slug", "thread"?: number}`: as `/api/review`, with the watch prompt: that tab's pi is to get the work merged, fixing failing checks, review comments and conflicts itself and asking only about critical design decisions, then follow the deploy and watch it for 30 minutes | no live pane (text) · unknown thread (404) |
| `POST /api/unarchive` | restore; refuses if an active job now holds the slug | — |
| `POST /api/delete` | delete forever; removes the job dir | not archived |
| `POST /api/reorder` | body `{"column": "draft\|working\|blocked\|done\|lane:<id>", "slugs": string[]}` — the column's full intended order; slugs the board no longer shows in that column are dropped silently | unknown column |
| `POST /api/columns` | `{"columns": string[]}` — the board's full column order; unknown keys are dropped, columns left out go last | — |
| `POST /api/lanes` | `{"op": "add", "name"}` → `{"ok": true, "lane": WebLane}`: a new lane after the last; `{"op": "rename", "id", "name"}` → `{"ok": true}`; `{"op": "remove", "id"}` → `{"ok": true}`: the lane goes, its jobs go back to the end of the columns their states name. Names are whitespace-collapsed, 1–40 characters | empty or long name (400) · unknown lane (404) |
| `POST /api/job/lane` | `{"slug", "lane": number}` — park the job in that lane, last; `0` returns it to the end of the column its state names. No state change; allowed in every state | archived · unknown lane (404) |
| `POST /api/job/color` | `{"slug", "color"}`; `""` clears; allowed in every state | unknown colour (400) |
| `POST /api/job/rename` | `{"slug", "to", "name"?}` → `{"ok": true, "slug": "<to>"}`: `to` is the new slug (rules below), `name` the new display name (whitespace-collapsed, ≤ 200 characters; `""` or absent = the job goes by its slug). Either may stay as it is. Allowed in every state; when the slug changes on a live job its tmux session is renamed too | taken · invalid · name too long (400) |
| `POST /api/job/thread` | `{"slug", "op": "open", "from"?: number, "name"}` → `{"ok": true, "thread": WebThread}`: another pi on the job in a tmux session of its own (`drv-<slug>-<id>-t<thread id>`), resumed on a copy of thread `from`'s conversation as it stands; the thread keeps the job's column until its pi reports. `{"slug", "op": "close", "id"}`: its pi is closed (session killed); the thread and its conversation stay with the job and its record stays readable. `{"slug", "op": "stop", "id"}`: Escape into its pane. `{"slug", "op": "retry", "id"}`: as `/api/retry`, for that pi. `{"slug", "op": "rename", "id", "name"}` (a tab's name, not the card's). The last open tab cannot be closed, whichever it is. `{"slug", "op": "restore"}` → `{"ok": true, "thread": WebThread}`: the thread closed last comes back — its pi started again on its conversation, at its prompt — in the slot its tab had; again for the one closed before it. `{"slug", "op": "order", "order": number[]}`: the tabs' order, by id; ids that are not the job's are dropped, tabs left out follow in the order they were opened, a tab opened later goes last. Names are whitespace-collapsed, 1–60 characters. Answers after the session is up (the start timeout applies) | job not open (not started, done) · archived · dir gone · pi or tmux not found · tmux failure · empty name · closed thread · nothing to retry / no live session · no closed tab to bring back (text) · long name (400) · unknown thread (404) |
| `POST /api/job/fork` | `{"slug", "to", "name"?}` → the fork's `JobForm`: a copy of the job — dir, model, colour, notes, links, and every open tab's conversation (each session file copied under a fresh session id, `parentSession` naming the original's), the tabs' names and order — as slug `to`, named `name` (same rules as rename), placed in the original's column right after it. A not-started draft's fork is a draft; a done job's fork is done (reactivate it to carry on from where the original stood, with the tabs it had open at DONE); an open job's fork (ready, working, blocked) gets a tmux session and pi for each tab, resumed on its copied conversation, keeps the original's column until its own pi reports, and answers after that session is up (the start timeout applies). Archived jobs cannot be forked — unarchive first | archived · slug taken · invalid slug · the original's own slug · name too long (400) · for an open job: dir gone · pi or tmux not found · tmux failure (text) |
| `GET /api/job/threads` | `?job_dir=<dir>` (a pi's `DRIVER_JOB_DIR`: its tab's dir) → `{"self": number, "threads": [{"id", "name", "state"}]}` — the job's tabs oldest first, closed ones included, `state` ∈ working \| waiting \| exited \| closed; `self` is the asking pi's tab. pi's way in | unknown dir (404) |
| `POST /api/job/threads/update` | `{"job_dir", "seen": string[]}` → `{"text": string, "carried": [{"thread", "entry"}], "peers": number, "self": {"id", "name", "from"?}}`: what the other threads said that the asking pi has not seen — every message of yours to them and their final answers whose entry id is not in `seen`, as text for the model (`""` when nothing is new), the (thread, entry) pairs it carries, how many other threads the job has (open or closed), who is asking: its tab's id and name, and the name of the thread it was opened from; and that tab's work, `"issue": string` and `"prs": string[]`. The extension calls it with every message of yours (docs/DESIGN.md "Threads: shared context") | unknown dir (404) |
| `GET /api/job/threads/history` | `?job_dir=<dir>&thread=<id>` → `{"text": string}`: that thread's whole conversation — every message, tool call and result, results cut to 2000 characters | unknown dir or thread (404) · bad thread (400) |
| `POST /api/job/threads/work` | `{"job_dir", "op", "url"?}` → `{"ok": true, "issue": string, "prs": string[]}`: the asking pi's tab's work. `op` show reads it; issue sets the issue to `url` (any http(s) link, in its page's form; empty clears it); add_pr adds an open pull request (a PR's sub-pages are the PR; once each, in the order added); remove_pr removes one. The extension's `driver_work` tool | not one of this tab's PRs (text) · not an http(s) link · bad op (400) · unknown dir (404) |
| `POST /api/job/threads/rename` | `{"job_dir", "name"}` → `{"ok": true, "name": string, "pi_name": string}`: the asking pi's tab takes the name, whitespace-collapsed, 1–60 characters, as `/api/job/thread` `rename` (the card keeps the job's name); `pi_name` is the name pi's session goes by, "<job> · <tab>". The extension calls it when the operator has told the thread what it is for | empty name (text) · long name (400) · unknown dir (404) |
| `POST /api/job/paste` | `{"slug", "thread"?: number, "text"}` — text into that tab's pi editor as one bracketed paste, nothing sent; ≤ 64000 characters | no live pane · nothing to paste (text) · too long (400) · unknown thread (404) |
| `GET /api/notices` | → `{"notices": [{"slug", "thread", "title", "body"}]}`: held open until a tab's pi stops on its own or exits (`thread` the tab's id; `title` is `<job> · <tab>`, the job alone for a tab named as it, `body` the reason), or for 25 s, when it answers an empty list. Driver.app keeps one open and posts what it hears as its own notifications; while a request is waiting the daemon posts no banner itself | — |
| `GET /api/context/browser` | → `{"url", "title", "text", "selected": boolean, "prompt"}`: the browser's (`DRIVER_BROWSER`) front tab — URL, title and the selected text, else the page's text (empty when the browser does not let Apple events run JavaScript) — and `prompt`, how it reads as a paste ("Context from my browser — …", text cut at 20000 characters). ⌘⇧V fetches this and posts it to `/api/job/paste` | browser not running · no front window · not a web page (text, 409) · Automation not granted (409, names the pane) |
| `GET /api/settings` | → `{"version", "binary", "home", "browser", "serve"}`: the install, for ⚙ | — |
| `POST /api/settings/probe` | `{"what": "folders"}` → `{"folders": [{"name", "state": ok \| denied \| missing}]}`: the daemon reads the Desktop, Documents and Downloads folders, so the prompts macOS puts up are driver's, now (the call waits on them). `{"what": "browser"}` → `{"ok": true, "title", "url", "text": boolean, "selected"}` or `{"ok": false, "error"}` | unknown what (400) |
| `POST /api/settings/open` | `{"pane": "full-disk-access" \| "files" \| "automation" \| "binary"}`: System Settings on that Privacy & Security pane; `binary` shows the installed driver in the Finder | unknown pane (400) |
| `GET /api/job/notes` | `?slug=<slug>` or `?job_dir=<dir>` → `{"text": string}`. `job_dir` is pi's way in (`DRIVER_JOB_DIR`; the job whose session files live there, whatever it was renamed to); the notes panel polls by slug | unknown job (404) |
| `POST /api/job/notes` | `{"slug" or "job_dir", "text", "op"?}`; `op` absent or `"replace"`: full replace; `"append"`: `text` added at the end after a blank line (the text alone when the notes are empty). Allowed in every state | > 64000 runes · nothing to add (400) · unknown op (400) |
| `POST /api/job/links` | `{"slug", "op": "add", "url"}` → `{"ok": true, "link": WebLink}` (yours, pinned); `{"slug", "op": "remove", "id"}` → `{"ok": true}`; `{"slug", "op": "pin", "url"}` → `{"ok": true, "pinned": boolean}` — the job's link for that URL, in any form of it, is pinned (`false` when the job has no such link; the board posts it for every link you open, wherever you click it, and for the links panel's 📌); `{"slug", "op": "unpin", "id"}` → `{"ok": true}`. The daemon adds links on its own too: every URL in your messages and in pi's replies, and the PR a `gh pr create` prints (docs/DESIGN.md "Link detection") | bad URL (must be http/https) · duplicate url (the same page under another URL too) |
| `POST /api/job/seen` | `{"slug", "thread"?: number}`: you are looking at that tab: clears its `attention` and the card's own (the overlay posts it for the tab in view; no rev bump, nothing else changes) | unknown thread (404) |
| `POST /api/job/open` | open the job's directory in the editor: `DRIVER_EDITOR` with the dir appended, else `code <dir>`, else `open -b com.microsoft.VSCode <dir>` (⌘-click on a card); allowed in every state, no state write | dir missing/not a directory · the editor command failed (its first output line) · it did not return within 15s |
| `POST /api/pr-attach` | `{"slug", "url"}` — idempotent add of a `github_pr` link, counted as added by hand (used by the daemon's own scanner; kept public for scripts) → `{"ok": true, "attached": boolean}` | not a GitHub PR URL |

Slug rules: `^[a-z0-9][a-z0-9-]{0,63}$`, unique among non-archived jobs.

`POST /api/queue` (and `/api/job/fork` of an open job) can take seconds (tmux +
pi startup). The client uses a longer timeout for them; a client-side timeout
is not a failed start.

## Job form

`GET /api/job/form?slug=<slug>` → `JobForm`

```ts
type JobForm = {
  slug: string; name: string; dir: string; model: string; color: string; notes: string;
  state: 'draft' | 'working' | 'blocked' | 'done';
  editable: boolean;           // dir/model editable: a not-started draft only (and not archived)
  archived: boolean;
  mtime: number;               // seconds; echo back on save for the optimistic lock
  links: WebLink[];
};
```

`POST /api/job/saveform` `{"slug", "dir", "model", "mtime"}` → `{"ok": true, "mtime": number}`.
Full replace of the two fields. `mtime` 0 skips the lock; otherwise a mismatch is
409 `"edited elsewhere — reload"`. Refuses (409) when not editable. Colour and notes
have their own routes and are not part of the form save.

`POST /api/job/create` `{"slug", "name"?, "dir"?, "model"?}` → `JobForm` (a
not-started draft; `name` is what the board calls the job — whitespace-collapsed,
≤ 200 characters, `""` = the slug; empty `dir` → `default_dir`). Slug taken, or
`dir` not an existing directory → 409; a name too long → 400. The board's NEW JOB dialog follows it with `/api/queue` at once,
so a new job opens on its pane; there is no spec anywhere in the API.

`GET /api/dirs?q=<path prefix>` → `{"dirs": string[]}` — directory autocomplete:
expands a leading `~`, lists subdirectories of the typed path's parent whose
names start with the last path component, absolute, sorted, max 50, hidden dirs
only when the typed component starts with `.`. Empty `q` lists `default_dir`'s
subdirectories.

`GET /api/models` → `{"models": [{"provider": string, "id": string}], "default": string}`
— parsed from `pi --list-models` (cached 10 minutes; `?refresh=1` re-runs it).
`default` is the `defaultModel` in `~/.pi/agent/settings.json` when readable.

## Conversation

`GET /api/job/conversation?slug=<slug>[&thread=<id>]` → `WebConversation` — the overlay's
record of the session: your messages and pi's final answer to each
(docs/DESIGN.md "Conversation record"). Derived on each request from the job's
current session file — the one pi is writing; the daemon follows pi to the new
file a `/fork` or `/new` inside it starts (docs/DESIGN.md "State derivation") —
cached on the file's path, size and mtime; a job with no session yet answers an
empty record. 404 for an unknown slug.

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

## Browser tabs

`GET /api/tabs` → `{"browser": "Google Chrome", "running": true, "tabs": [{"url", "title", "window", "index", "active"}]}`

The open http(s) tabs of the operator's browser (`DRIVER_BROWSER`, default `Google Chrome`; any Chromium-family browser with Chrome's AppleScript dictionary works), windows front to back, `window`/`index` 1-based, `active` marking each window's selected tab. A browser with no process answers `running: false` and an empty list rather than being launched. 503 with a sentence when macOS has not granted driver Automation access to the browser (System Settings › Privacy & Security › Automation) or the browser does not answer within 20s. The links panel's `⊞ tabs` picker is the only consumer; attaching is the ordinary `/api/job/links` add of the tab's URL.

## Terminal

`GET /api/term?slug=<slug>[&thread=<id>]` — websocket upgrade (`thread`: that tab's pane). 404 `{"error":"no such job"}` /
409 `{"error":"no live session"}` as plain HTTP before upgrading when there is
nothing to attach to. After upgrade:

- **client → server**: binary frames = raw input bytes for the pty; text frames =
  JSON `{"type":"resize","cols":N,"rows":N}` (send one immediately after open).
- **server → client**: binary frames = pty output bytes; text frames = JSON
  `{"type":"exit","code":N}` right before the server closes (the attach process
  ended: session killed or detached).

The server runs `tmux attach-session -t <session>` on a pty per socket;
closing the socket ends the attach. Many sockets per job are fine.

## Static

`/` and `/assets/*` serve the embedded SPA (`web/_ui/dist`); `/assets/*` is
immutable-cached, everything else `no-cache`. Hash routing (`#/`) means no SPA
fallback is needed.
