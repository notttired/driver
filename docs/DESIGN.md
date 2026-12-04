# driver — design

A macOS board for `pi` coding-agent sessions. One long-lived Go daemon
(`driver serve`) owns a SQLite database and a tick loop; a React board served by
that daemon is shown in a frameless WKWebView shell (`Driver.app`) and in any
browser. A project is a folder with a board of its own; each card on it is a
thread: a tmux session running `pi` in the project's folder. The board shows
the real pane through an embedded terminal.

It is a deliberate fork-by-lift of [kraken](../../kraken): the board, its drag
rules, its look, the store and daemon patterns, and the WKWebView shell are
kraken's, carried over file by file and trimmed. Everything Claude/Codex/zeus,
multi-machine (tailnet, iOS, pairing), intake (Slack, Linear), and workflow
(crew, skills, threads, artifacts, doc questions, feedback, dream, mind, goals,
usage, accounts, self-update) is left out on purpose.

## Decisions (from the planning conversation, 2026-10-27)

- Native shell = WKWebView over the web board (kraken's approach), built with the
  Command Line Tools alone (no Xcode on this Mac): `swiftc`, `plutil`,
  `iconutil`, ad-hoc `codesign`.
- Engine = Go daemon derived from kraken; harness = `pi` 1.4.0, run as a TUI in a
  tmux session per job. The daemon never runs pi headless.
- No worktree/branch management: **the agent manages its own checkout.** A job
  names a working directory (`dir`), nothing more. Jobs may be multi-repo or
  repo-less.
- Card detail = the live tmux pane (xterm.js attached over a websocket) plus
  **notes** and a **conversation record**. The record (2026-10-28)
  is read-only: your messages and pi's final answer to each, read from the
  session file — the narration between tool calls, the tool calls and their
  output stay in the pane. No composer, no question buttons: you type in the
  pane. Cards show status and age only (plus their tabs' work).
- No spec step (same day, later): creating a job opens pi at once and the card
  opens on its pane; the first message is typed to pi itself. A job whose pi is
  up but has not been briefed stays in DRAFT (stored `ready`) and moves to
  WORKING by itself when pi starts on that message.
- Notes are the operator's; pi reads or changes them only when asked
  (2026-11-13). The extension gives pi a `driver_notes` tool (read, append,
  replace) whose guidelines tell it to use the tool only when the operator
  asks — a prompt rule, not a lock. The tool finds its job by the job dir it
  was started in (`DRIVER_JOB_DIR`), which a rename leaves alone, never by
  `DRIVER_JOB_SLUG`, which a rename makes stale. The notes panel polls them
  every 3s and takes what is on the daemon whenever it has nothing unsaved;
  while the operator has unsaved typing, theirs wins and the autosave
  overwrites whatever pi wrote in those few hundred milliseconds. Until
  2026-11-13 notes never entered pi's context.
- Links (until 2026-11-30, replaced by "Links are a tab's work" below): URLs with a detected kind (GitHub PR, GitHub, Slack, Linear, other)
  and no labels — a chip reads as the PR number or the host. GitHub PR links
  show open/draft/merged/closed, polled with `gh`. Attached by hand (typed, or
  picked from the browser's tabs) or by the daemon: every URL in the
  conversation — your messages and pi's replies — and the PR the agent opens
  (`gh pr create` in a bash tool call). What you hand the agent and what it
  hands back is what the job is about, so it belongs on the card. Chips, the
  URLs in the links panel and the URLs in the pane open in the browser (click
  or ⌘-click; the pane wants ⌘, as any terminal does).
- Link order (2026-11-06, gone 2026-11-30): the pinned links first, the last pinned on top,
  then the rest, newest first (by when the link first arrived). A link is
  pinned when you open it (anywhere — chip, links panel, record, pane), press
  its 📌 in the links panel or add it by hand, and stays pinned until you
  press 📌 again; opening a pinned link puts it back on top. Until 2026-11-06
  the links you mentioned in a message came first, then the pinned ones, each
  group most mentioned first: a first message carrying nine links held all
  five visible rows, and a fresh 📌 landed out of sight. Mentions are still
  counted, shown as ×N: a mention is a message that carries the URL (yours or
  pi's, or the result of the `gh pr create` that printed it); a link added by
  hand counts one. The panel's list shows five rows and scrolls for the rest;
  the card shows the same first five as chips and "+N" for the rest.
- One link per page (2026-11-06; kept for a tab's work, `LinkURL`): a link is stored under its page's URL — no
  `#…` fragment (a `#/…` or `#!…` route stays: single-page apps route on
  it), no trailing `/`, and every page of a GitHub or Delta pull request
  (`/files`, `/changes`, `/commits/<sha>`, …) as the pull request itself. The
  same page arriving under another URL is a mention of the link already
  there, adding it by hand is refused as a duplicate, and opening or pinning
  it under any form pins that link. Until then `…/pull/7454` and two
  `…/pull/7454#discussion_r…` were three links; `driver serve` folds such
  links into one when it starts (every mention, the earliest arrival and the
  latest pin kept). The cost: a link to one commit or line opens the pull
  request or the file; the exact URL stays clickable in the record.
- macOS notifications when a tab's pi stops for you or exits ("Notices" below).
- Retry (2026-11-02): network drops leave pi up but stuck on a failed turn
  ("Connection error.", "Request timed out.", "terminated" — after its own
  three retries), and a console logout kills every pi at once (dead panes,
  `exited`). Both are told apart from a job that finished and waits on you:
  such cards read `✗ <error>` or `✕ exited`, the BLOCKED head carries
  `↻ retry N` for all of them, and the overlay a RETRY for one. The head
  counts tabs, not cards: every pi of the column's jobs whose tab is
  `retryable`, each retried on its own (`/api/job/thread` `retry`).
- Retry at start (2026-11-15): a shutdown or a logout kills every pi, and
  `driver serve` comes back at login to a board of `✕ exited` cards that sat
  there until each was retried by hand. Now the daemon retries them itself.
- ⌘-click on a card (or on the dir in the overlay head) opens the job's
  directory in VS Code: the daemon runs `code <dir>` (`DRIVER_EDITOR` swaps the
  command, `open -b com.microsoft.VSCode` covers a missing CLI). No editor
  links, no button: the gesture is the whole feature.
- Kept from kraken: four columns (draft · working · blocked · done), drag to
  reorder and to transition, archive drawer under DONE, 8-colour job stripe,
  rename, theme + accent, daemon health in the chrome. kraken's board filter
  (⌘K narrowing the columns) became the palette (2026-11-17): a popup over
  everything, Raycast-fashion, listing every pane — each job and each of its
  threads, archived last — with its column and status, narrowing as you type
  to what the words are found in. A word counts where it is found (lib/
  palette.ts): the title or slug most (a prefix more, the whole more still),
  then thread names, the directory, the column or lane name, the status
  words, the model, a tab's issue or PRs, the tool pi is in; a title the word only
  abbreviates (its initials, or letters in order within one word) counts
  least, and letters scattered across words do not count. Every word must
  land somewhere; rows carry the reason when it was not the title (the
  link, the dir, the model). ⏎ opens the pane — a thread's row opens the job
  on that tab — ⌘⏎ opens the directory in the editor. The columns are no
  longer filtered: the board is always the whole board.
- Lanes: columns of your own (`+` at the end of the board; rename by
  clicking the name, ✕ to remove). A lane is a parking place, not a state: a
  card dragged into one keeps its state and stays put while the state changes;
  dragged back out it can only land in the column its state names, so a drag
  out of a lane is never a way to start, stop or finish anything. DONE (the
  overlay button) finishes the job and takes it out of the lane. Removing a
  lane returns its cards to their state columns too. The day-old-done sweep
  leaves parked cards alone.
- Threads (2026-11-17): a job can carry more than one pi. The tabs above
  the pane are its pis — the first, opened by START, then every thread
  opened with `+`: a copy of the conversation in the current tab up to its finished work
  (`pi.ForkSessionFinished`: when the branch's last turn has no final answer
  yet, the copy ends at the last answer, so a thread opened mid-turn starts
  from settled ground rather than an unanswered prompt and tool calls in
  flight — it hears that turn's answer later, with its question, as peer
  context; the job fork still copies whole) with a pi of its own resumed on
  it, in a tmux session of
  its own (`drv-<slug>-<id>-t<n>`: windows in one session would share the
  session's current window across every attached client, so the board's pane
  and a `tmux attach` would fight over the tab shown), in the job's dir,
  under a name typed in the tab row (⌘T skips the row: the default "thread
  N", renamed later if wanted). Every thread is a full agent with the
  same tools; they share one checkout, so the operator's rule is a git
  worktree per thread that changes code. The card folds its threads
  together: working while any works, else blocked when any waits (the first
  such pi speaks for the card), with the one-tick hold and the ring as ever.
  Each tab has its own pane
  (`/api/term?thread=`), its own record (`/api/job/conversation?thread=`),
  STOP and RETRY; the tab a job is left on is remembered per job (this
  browser's, in localStorage, like the folded columns); ⌘⇧] / ⌘⇧[ step
  through the tabs, round the end (a
  document listener keyed on the bracket key codes, so the pane — which
  leaves ⌘-combinations to the page — and the sidebar both hear it). ⌘W
  closes what is on top: the palette, a dialog, the thread tab in view
  (at once, as ✕ does — nothing is lost: the row and its conversation stay),
  else the job overlay; never the board. The first tab closes like the
  rest while another is open ("Every pi a tab" below). The last tab cannot
  be closed (⌘W on it closes the overlay). Driver.app
  drops the File ▸ Close menu item (`CommandGroup(replacing: .saveItem)`)
  so the key reaches the page instead of closing the window — which the
  traffic light still does. ✕ closes a thread's pi; the row and its conversation stay
  (what it said is still part of the job: the tab goes, the record remains
  readable). DONE closes every thread, CANCEL drops them. The daemon
  follows each tab's session file and brings it back at start. v10 adds `threads`.
- Threads: shared context (2026-11-17). The threads hear each other, at the
  operator's pace. Every message the operator sends a thread arrives with
  what the other threads said since that thread last heard from them — the
  operator's messages to them and their final answers (what the record
  shows: no narration, tool calls, results or thinking), the last message
  marked "in progress, no answer yet" while a peer is on it, failed and
  interrupted turns marked as such, and every answer with its question: an
  answer whose question was heard before it was answered (in progress then,
  or the hearer opened mid-turn) brings the question along again, marked
  "asked earlier", so a pair always reads whole — grouped by thread with its state
  (working, waiting, exited, closed), under a preamble that says Driver
  added it, that it is context and not instructions, and that a
  contradiction with the thread's own work is reason to stop and ask. An
  update never wakes a thread: the extension asks the daemon at
  `before_agent_start` (a message of the operator's starting a run) and at
  `turn_end` when a message of the operator's is queued for delivery (it
  lands right before it). The update is a `custom_message` of type
  `driver-peers` (`pi.PeersType`) — a user-role message in the model's
  context — whose `details.carried` names every peer message it brought
  (thread id, entry id). What a thread has heard is read from its live
  branch, never a stored marker: the extension sends the daemon every entry
  id on the branch (a thread opened from another shares its entries up to
  the fork, so a peer's older messages are not news) and every id its
  `driver-peers` messages carried; a `/tree` jump to an older point
  therefore hears again what the abandoned branch had heard. Closed threads
  speak too. Final answers only is a deliberate trade: a peer's reasoning is
  noise to another agent, and the evidence (errors, file contents, output)
  is one `driver_threads` call away — `history` renders a thread's whole
  branch (`pi.Transcript`: every message, tool call and result, results cut
  to 2000 characters). While a job has other threads, open or closed, each
  pi's system prompt carries a `driver_threads` section with the rules: a
  git worktree of its own before the first change to files or git (threads
  share one checkout; by instruction, since the agent manages its own
  checkout and a worktree in a monorepo is expensive to set up — the
  operator cleans worktrees up), what it changed at the end of every answer
  (that is all the others see), stop and tell the operator on a
  contradiction, and the tool. Driver never removes worktrees.
- Threads name themselves (2026-11-23). "thread N" is reused as threads
  close, so a number does not say which thread holds which work, and a
  thread asked an ambiguous question answers for its own work. The rules
  therefore tell a thread to name its tab once the operator says what the
  thread is for, in a few words, and only then: never on its own guess or
  from the task it was given. `driver_threads` `rename` posts
  `/api/job/threads/rename`, which renames the asking pi's thread as a
  double-click does and answers the name pi's session takes
  (`ThreadPiName`, "<job> · <thread>", as at launch), which the extension
  sets with `pi.setSessionName` so the footer follows the tab. The first
  tab names itself like any other; the card keeps the job's name.
- A new thread has context, not a job (2026-11-30). A thread opened from
  another read the copied conversation as its own past: it called the
  source's PRs and changes its own, committed and edited PRs in the
  source's worktree, steered its subagents and took up what its last answer
  said it would do next (in the logs, 23 of 113 threads wrote in a worktree
  from the copy, and 19 claimed the copied work), so the operator opened
  threads with "You're a side thread … just answer". Nothing marked where
  the copy ended. Now `OpenThread` ends the copy with a `driver-fork`
  custom message (`pi.AppendNote`, chained to the copy's last entry, so pi
  resumes on it and the model reads it with every turn after): this
  thread's name, when it was opened and from which thread; that everything
  above is that thread's, copied for context; that its worktrees, branches,
  PRs, drafts, subagents, background runs and promised next steps stay
  its; and to make a change to another thread's work from a worktree of
  its own, saying whose it is. The thread records its source
  (`threads.opened_from`, v15), and each update now names the thread
  asking and its source (`self`), so the rules open with "You are thread
  X, opened from thread Y" and add the ownership rule. A job fork's tabs
  get no note: they carry on as the tabs they copy.
- Projects (2026-12-02, being built on the `projects` branch; the plan and
  its settled decisions are issue #10). Jobs had grown into long-lived
  projects with many threads each, so the threads are what need a board:
  each project becomes a tab across the top with a board of its own, and
  each card on it is one thread. Storage first (v17, `moveToProjects`): a
  thread carries what a card needs — `state`, `outcome`, `finished_at`,
  `archived_at`, `lane_id`, `model`, `color`, `updated_at` (every write
  stamps it but the ring's, `SetThreadAttention`; the tick's state write
  is a compare-and-set on the state it read, `MoveThreadState`, as the
  job's was gated on `rev`) — and a project (still a `jobs` row) a
  `label`, a `position` in the tab row and `closed_at`. Columns of your
  own belong to a project (`lanes.job_id`), as do the column order (kv
  `board-columns:<job id>`) and the order of cards in a column
  (`card_order`). The move turns each active job into an open project (a
  done one into a closed project whose tabs DONE closed come back when it
  is reopened; an archived one is left as it is and listed nowhere), each
  open tab into a card in the column its own pi's state names (its
  `status.json`, read once by the move, which also dates the card; its
  job's state when its pi left no word) — a job's state was its tabs'
  folded together, so six idle tabs of a working job would otherwise have
  landed in WORKING and rung a tick later — in tab order, each closed tab
  into an archived card, and a job parked in a lane into a
  project labelled with the lane's name; every project gets a copy of the
  lanes and of the column order, and the tabs follow the board as it
  read, column by column.
  The daemon and the API moved over next. A thread has the life a job had:
  the tick observes every thread that has a pi, in every open project,
  and stores that thread's state (held one tick, as a job's was), its ring
  and its place at the end of the column it arrives in; start, stop, done,
  cancel, reactivate, retry, archive, unarchive and delete act on one
  thread, and done on one leaves the others running. Nothing writes a
  job's state any more, and nothing folds threads into one reading
  (`Observe` and `Combine` are gone). A notice is posted for a stop the
  daemon watched happen (`Daemon.up`: it has seen that pi up), so a pi
  that stopped while the daemon was down still rings its card and is not
  announced, as before.
  NEW THREAD is a blank conversation (`NewThread`): the main context every
  tab was once copied from is gone. Fork is a card's own action
  (`ForkThread`, what `+` did for a tab): the conversation up to its
  finished work, the fork note, the source's model and colour, a pi of
  its own — stored `blocked`, since it comes up waiting on you (stored as
  its source, a working thread's fork rang and was announced a tick
  later) — and placed after its source when they share a column. A thread
  opened with no name is "thread N", N counting every thread the project
  has had, archived ones too, so a number is not handed out twice (the
  mix-up this began with: "thread 3" had been three different tabs).
  Forking a whole job is gone.
  A project is made from a name, a folder and a model (`CreateProject`;
  the slug is the name's, made unique), copying the columns and their
  order from the project in view, with no threads. Closing one
  (`CloseProject`) stamps `closed_at` and then closes its pis; the cards
  keep their states, which is the record of what was running, so
  reopening (`ReopenProject`) starts those pis again on their
  conversations — a thread closed mid-turn goes on with `continue`, the
  rest come back at their prompts — before it clears the stamp. In that
  order, and with the tick taking its tmux snapshot before it lists the
  projects, no tick sees an open project's pi missing and reports an
  exit. The last open project stays; only a closed one is deleted
  (`DeleteProject`: its rows and its folder under `~/.driver/jobs`).
  Every thread still hears every other thread of its project, done and
  archived ones included, but a thread that was not forked hears only
  what is said after it was opened (`PeerUpdate` skips older messages,
  and the session files last written before it): in logan-issue the
  whole history was some 340k tokens. Its first update names instead the
  open threads that were there before it, one line each with state,
  issue and open PRs, carried as the pair (its id, `driver-roster`) so
  it comes once. Older history stays a `driver_threads` call away. A
  forked thread has heard what its source had, as before.
  A thread's row is written not started and takes its state with its
  session name in one write once tmux has it (`addThread`), and the tick
  lists the threads before it takes its tmux snapshot: a thread the tick
  reads as open has a session the snapshot can see, so a pi missing from
  it is a pi that went (a thread made a moment earlier was called exited,
  with a ring, before its pi was up). Before any state write the tick
  reads the project again and leaves a closed one alone.
  The board (`web/_ui`): `ProjectTabs` is what `ThreadTabs` was for a
  job's tabs — drag to move, double-click to edit, ✕ to close, `+` — one
  level up; a card is a thread (`WebCard`, keyed by its id), so every
  drag and button posts `{slug, thread}`; the overlay shows one thread
  and lost its tab row; the tab keys moved up to projects and the card
  got ⌘D and ⌘] / ⌘[ ("Board rules" below). The slug is made by the
  daemon now, so the page no longer previews one.
- Links are a tab's work (2026-11-30). The links panel gathered every URL
  in the conversation, plus what was added by hand or picked from the
  browser's tabs, pinned and polled with `gh`: a long list, mostly noise,
  and five chips on the card that rarely said what the job was doing. Now
  the job's links are its tabs' work ("A tab's work" below): each tab's
  issue and open PRs, set by its pi, plain links with no status (any host
  works, and nothing polls). The card shows the issues and PRs of its open
  tabs, each once, in tab order; the overlay's head shows the tab in
  view's; each tab a small mark (`#N ⇡2`). Gone: the scanner, PR polling,
  `/api/job/links`, `/api/pr-attach`, `/api/tabs` and the browser-tab
  picker, the links panel, pinning. The `links` and `link_mentions`
  tables stay in the database, no longer read.
- A tab's work and the skills Driver ships (2026-11-30). Planning issues is
  a skill, loaded when asked; keeping an issue current has to hold on
  every turn a tab works it, so it is Driver's own rule. Each tab carries
  an issue (any link) and its open pull requests (`threads.issue_url`,
  `threads.pr_urls`, v16), set by pi with `driver_work` through
  `/api/job/threads/work` (`Service.SetWork`: a link in its page's form,
  `LinkURL`; a PR once). Every pi's system prompt has a `driver_work`
  section telling it to keep them current; a tab with an issue gets the
  upkeep rules there too, re-sent with every message so they outlive a
  compaction and a restart, and in `driver_work`'s reply when it sets an
  issue (the section reaches the tab only with the next message, so the
  take-over would wait a turn otherwise). The issue is the tab's to keep
  current whoever wrote it — an ask before editing an issue someone else
  wrote made a pi treat the issue it was handed as not its own (Dec 1) —
  so the rules: assign on taking it over; update it in the turn anything
  about it changes, ticking finished steps and saying where open ones
  stand, in place; bring all of it up to date on any edit, not only the
  part asked about; record what is found when it differs from what the
  operator said, and say so, rather than ask how to record it; link the
  PRs; say when blocked; close it when the work has merged; nothing posted
  twice; and ask first only before taking an issue assigned to someone
  else, touching an issue that is not the tab's, or bringing in other
  people. The
  update the extension already fetches per message carries the tab's work,
  so this costs no call. The skills ship in the binary like the extension
  (`ext/skills`, `ext.WriteSkills`) and the extension offers their folder
  on `resources_discover`, so a `/reload` brings them to a running pi;
  `github-issues` plans and files only, and hands each sub-issue to a
  thread to take over.
- Every pi a tab (2026-11-29). The job row carried the first pi
  (`pi_session`, `tmux`, `thread_name`, `own_attention_at`) and every path
  that touched a pi had a branch for it, which kept letting features miss
  the threads (the BLOCKED head's retry, renaming the first tab). Now every
  pi is a `threads` row and a job's tabs are its open rows, in the tab
  order. START opens the first (`addThread` with no source, named as the
  job, in `t<id>` under the job dir); the tick observes, rings, follows
  and brings back each tab the same way, and `Observe` folds their
  observations into the card's state (an open job with no tab reads
  `exited`). The per-tab verbs take any tab; the last open tab cannot be
  closed, whichever it is. The job-level verbs act on every tab: the
  card's stop (`/api/stop`, the working → blocked drag) sends Escape to
  every tab that reads working (`workingTabs`); `/api/retry` retries every
  tab that can be; DONE records the tabs it closes (kv `done-tabs:<job
  id>`) and reactivate reopens them as ⌘⇧T does (`reopen`; the tab closed
  last when DONE recorded none); a fork copies every open tab — a whole
  copy of each conversation (`addThread` with `pi.ForkSession`), its pi
  started, names and order kept — and a done job's fork copies the tabs
  DONE recorded, as closed tabs recorded for its own reactivate. A tab
  resumed mid-turn by a retry puts its blocked job back in WORKING at once
  (`resumed`); the tick retries tabs it brings back at start after its
  state write, so the two writes do not race. The API keeps "tab 0" (or
  no tab) for the tab a job shows when none is named: its first open tab,
  else the first tab DONE recorded, else the tab closed last
  (`DefaultTab`); a job with no tab at all answers that as a refusal. A
  tab keeps the tmux session it was started in (`threads.tmux`;
  `freshThreadSession` names a new one), so v14 (a Go step:
  `moveFirstPis`) moves each job's first pi into `threads` without
  touching a live pane: its session, session file and dir as they are,
  under its tab's name (`thread_name`, else the job's), closed (and
  recorded for reactivate) on a done job, in its place in the tab order
  (first when none was saved), with the scanner's offsets and the ring;
  the job row's pi columns are emptied and no longer read.
- Tab rings (2026-11-23). The card's ring comes on only when the whole
  card turns blocked, so a thread that stopped while another worked left
  nothing on the board. Each tab now has a ring of its own
  (`threads.attention_at`, v12; the first tab's was `jobs.own_attention_at`
  until v14),
  set and cleared by the tick the way the card's is: each pi's state goes
  through `holdBlocked` and `classify` on its own (`Daemon.ring`, in
  memory per scan key; nothing rings on the first reading after a start),
  on when it stops on its own, off when it works again. The card shows its
  ring while it has its own or any tab does. The overlay acknowledges the
  tab in view (`/api/job/seen` with `thread`), which takes the card's own
  ring too; a tab that is not in view keeps its ring, so the card keeps
  ringing until every tab that rang has been looked at.
- Review (2026-11-25). REVIEW, before WATCH in the overlay of a working or
  blocked job, asks the pi of the tab in view for an adversarial review of
  its own work by a second agent: `/api/review` pastes `ReviewPrompt` into
  that pane (one bracketed paste, then Enter, so a multi-line prompt
  arrives as one message), and that is all. No column and no stored
  state: the tick moves the card to working while pi is on it and back
  when it reports. The prompt names the `ae-deep-reviewer` subagent
  (the operator's own, in `~/.pi/agent/agents/`, run through pi-subagents)
  and is the operator's go-ahead to delegate; it asks for the findings
  with pi's view on each and no code changes, and for pi to stop rather
  than review in the agent's place when the agent cannot be spawned. The
  agent is not shipped with driver: every pi a job runs loads the
  operator's pi setup. The prompt is fixed. The button is disabled on a
  tab whose pi is gone.
- Watch is a prompt, not a column (2026-11-26). WATCH used to park the job
  in a built-in WATCHING column, always spoke to the job's own pi,
  relaunched a pi that was gone, and sent a prompt edited from the
  column's head. It is REVIEW with another text now: `/api/watch` pastes
  `WatchPrompt` into the pane of the tab in view through the same
  `Service.ask` and `tabAction`, on a working or blocked job whose pi is
  up. Gone with the column: `jobs.watching_at` (v13 drops it, and the
  column's saved order), `/api/watch-prompt`, `watch_prompt` and
  `watching` on the board, the prompt editor, the drag rules for the
  column. A `watching` key in a saved column order is dropped as any
  unknown key is.
- Watch gets it merged (2026-11-27). The watch prompt used to wait: a
  failing check, a review comment or a conflict was reported and pi
  stopped, changing no code. That left the operator to carry every small
  thing to the merge. `WatchPrompt` now makes the merge pi's job: fix
  failing checks and bugs, make the change a review comment asks for and
  reply, bring a stale or conflicting branch up to date, merge once it is
  approved and green, merge again when a merge fails, and wait (looking
  again every few minutes) while there is nothing else to do. It is not to
  stop before the merge. It asks the operator only about a critical design
  decision (one that changes what the work does or how it is built beyond
  what was agreed); the one other reason to stop is something only the
  operator can clear, such as an expired login, since the alternative is
  a pi retrying for ever. The old "do not force anything" stays as rules
  it may not go around: no skipped or disabled checks, no merge without
  the required approvals, no force-push over someone else's commits.
  After the merge the prompt is as before: follow the deploy, watch for
  30 minutes, change no code, report. A watch can now run for as long as
  review takes; the card reads working throughout.
- Notices (2026-11-27). A notification used to come from two places: the
  card, when its stored state turned blocked, and a thread, when it
  stopped. The thread's fired at once and the card's after the one-tick
  hold, so the last thread to stop was told twice, two seconds apart. Now
  there is one source: a tab. `Daemon.ring`, which already decides a
  tab's ring, hands back the reason when a pi stops on its own (never
  `aborted`), or when a pi that was waiting exits, and the tick makes a
  `Notice{slug, thread, title, body}` of it: `<job> · <thread>` (the
  job's name alone for a first tab that carries it) and the reason. The
  card posts nothing. The cost: a pi that stopped while the daemon itself
  was down is not told about, since a tab's first reading has nothing to
  compare with; the card's ring still shows it.
  A click has to lead to the tab, and a banner posted by `osascript`
  belongs to Script Editor. So Driver.app posts them: it keeps
  `GET /api/notices` open (held 25 s, by `URLSession` rather than the
  page, whose timers stop when the window is hidden), posts each notice
  through `UNUserNotificationCenter` with the slug and thread in its
  `userInfo`, and on a click comes forward and tells the page
  (`window.driverPendingOpen` and a `driver:open` event; the page opens
  the job on that tab once its board has loaded, as the palette does).
  While a request is waiting the daemon hands the notice over and posts
  nothing itself; with no app listening, or one the operator has not
  allowed to notify, it falls back to `osascript`. The log says which
  (`notice … (app)` or `(banner)`).
- Tabs: bring one back, move them (2026-11-27). ⌘⇧T is the browser's:
  `RestoreThread` takes the job's thread closed last, starts its pi again
  on its session file (`restartThread`, at its prompt) and clears
  `closed_at`. "Last" needs an order finer than a second, since DONE and a
  run of ⌘W close several at once: every close stamps `closed_at` later
  than any other on the job (`closeStamp`), so the stamps are the stack.
  A first tab that was closed comes back as a thread like any other.
  A tab is moved by dragging it (dnd-kit, its own context: the board's
  does not reach the overlay; mouse and touch only, so Space and Enter on
  a tab stay a click). The order is the daemon's, one list of tab ids per
  job (kv `tab-order:<job id>`), read as the
  board's column order is: ids that are no tab now are skipped, tabs it
  leaves out follow in the order they were opened. Closed tabs keep
  their place in the list, which is how a restored one finds its slot.
  The first tab is a tab like the rest and sits wherever it is put.
  Only the tabs follow
  the order (and ⌘⇧] / ⌘⇧[ through them); `driver_threads` and the
  peers' context still read oldest first. Driver.app turns AppKit's
  window tabbing off: with it on, View ▸ Show Tab Bar holds ⇧⌘T and the
  page never sees the key.
- Paste context and the ⚙ settings (2026-11-19). ⌘⇧V in a job puts the
  browser's front tab into the pane in view — URL, title and the selected
  text, else the page's text — as one bracketed paste with nothing sent
  (`Tmux.PasteOnly`; REVIEW's paste with the Enter left off; each paste
  goes through a tmux buffer of its own, `driver-paste-<pid>-<n>`, since
  one shared buffer let two pastes at once swap panes), headed
  "Context from my browser — <title>" so pi knows where it came from, cut
  at 20,000 characters. The daemon reads the tab over Apple events
  (`FrontTabContext`); the text step runs JavaScript in
  the tab, which the browser allows only with its "Allow JavaScript from
  Apple Events" switch on — off, the paste is URL and title. Our own key,
  not a Raycast script: the board must not depend on another tool being
  installed; `/api/job/paste` is public all the same, so one can. Slack has
  no Apple events for what is on screen; its route is a copied message
  link, which pi's Slack tool reads. The ⚙ in the chrome is where macOS's
  questions are asked for rather than met mid-task: "ask now" has the daemon
  read the three protected folders (`ProbeFolders`), so the prompts come up
  in driver's name there and then; buttons open the Full Disk Access and
  Automation panes and show the binary in the Finder (`OpenSystemPane`);
  "test" reads the front tab and says which of the two switches is missing.
- Every column, state columns and lanes alike, is dragged by its head into
  any order; the order is saved in the daemon (kv `board-columns`). `«` in a
  head folds the column to a strip (name, count; still a drop target) and the
  strip expands it; which columns are folded is this browser's to remember
  (localStorage), like the archive drawer.

## Layout

```
cmd/driver/           main.go — `driver serve [-p 7781]`, `driver version`
internal/store/       SQLite (modernc.org/sqlite, pure Go): schema, jobs, threads, order, lanes, kv
internal/jobs/        Projects and threads: create/edit/close/reopen/delete, the
                      thread verbs (new, fork, start, stop, done, kill, reactivate,
                      retry, archive), columns and card order, state derivation,
                      tmux + pi launch, tick loop, notifications
internal/pi/          pi session JSONL reader (the conversation record), status.json reader,
                      `pi --list-models` parser
internal/term/        pty ⇄ websocket bridge around `tmux attach-session`
internal/api/         HTTP handlers (see docs/API.md); the board payload
internal/util/        env file loader, small helpers
web/embed.go          //go:embed all:_ui/dist
web/serve.go          static files + /api mux on 127.0.0.1:<port>
web/_ui/              Vite + React + TypeScript SPA (kraken's board, trimmed, one per project) + xterm.js + react-markdown
ext/driver.ts         the pi extension (status.json writer, the driver_notes, driver_work and
                      driver_threads tools); embedded in the binary and written to
                      ~/.driver/ext/driver.ts on every serve start;
                      ext/driver.test.ts runs under `node --test`
ext/skills/           the pi skills Driver ships (github-issues); embedded, written to
                      ~/.driver/ext/skills/ on every serve start (what the binary no longer
                      ships goes) and offered to every pi by the extension
macos/                Driver.app: DriverApp.swift, ServerConfig.swift, project.yml,
                      Generated-Info.plist, build-without-xcode.sh, AppIcon-1024.png
Makefile              build · install · install-serve (launchd) · mac · install-mac · dev · test
docs/                 this file, API.md
CHANGELOG.md          every change since the fork from kraken, newest first
```

## Names, paths, knobs

| thing | value |
|---|---|
| home | `~/.driver` (`DRIVER_HOME`) |
| database | `~/.driver/driver.db` (`DRIVER_DB_PATH`), WAL |
| env file | `~/.driver/env` — `KEY=VALUE` lines, `#` comments; loaded by `driver serve` and the Makefile |
| project dir | `~/.driver/jobs/<slug>-<id>/` (named when its first thread opened; a rename leaves it); each thread's files in `t<thread id>/` beneath: `session.jsonl` (and any session file pi moves to — "State derivation"), `status.json` (a first pi from before v14 keeps the project dir itself) |
| log | `~/.driver/driver.log` (launchd stdout/stderr) |
| port | `7781` (`-p`, `DRIVER_PORT`); loopback only |
| tmux session | one per thread: `drv-<slug>-<project id>-t<thread id>` (the name it was started under, `threads.tmux`: a first pi from before v14 keeps `drv-<slug>-<id>`), session option `@driver-job=<slug>` |
| launchd label | `dev.notttired.driver` (`DRIVER_LABEL`) |
| app bundle id | `dev.notttired.DriverMac`, product `Driver` |
| operator name | `DRIVER_OPERATOR` else `$USER` |
| default folder for new projects | `DRIVER_DEFAULT_DIR` else `$HOME` |
| pi binary | `DRIVER_PI` else `pi` on PATH |
| extra pi flags | `DRIVER_PI_FLAGS` (default `-a`, trust project files; set empty to disable) |
| binary install dir | `DRIVER_BIN_DIR` else `~/.local/bin` |
| app install dir | `DRIVER_APP_DIR` else `/Applications` |
| notifications | `DRIVER_NOTIFY=off` disables |
| editor for ⌘-click | `DRIVER_EDITOR` (a command, dir appended) else `code`, else `open -b com.microsoft.VSCode` |
| PATH for launchd | `PATH=` line in the env file (pi, tmux, gh, node live outside launchd's PATH) |
| code-signing identifier | `dev.notttired.driver` (`DRIVER_CODE_ID`): `make install` ad-hoc re-signs the binary under it with a designated requirement of the identifier alone, so a Full Disk Access grant (which Privacy & Security keys on that requirement — Go's own signature, `a.out`, makes it the build's hash) holds across installs. Every pi a thread runs is driver's child to TCC (the launchd job is the responsible process), so without the grant a read of the Desktop, Documents or Downloads folder prompts in driver's name |

Kraken (`~/.kraken`, port 7777, `cell-*` sessions, `@kraken-job`) coexists on
the same Mac; nothing here reads or writes its paths.

## Model

A **project** is a `jobs` row. Columns the code reads: `id, slug, name, dir,
model, color, notes, label, position, closed_at, created_at, updated_at, rev`.
`name` is what its tab says (whitespace-collapsed, ≤ 200 runes); the slug made
from it is the identifier — the API, `drv-<slug>-<id>-t<thread id>`, the
project dir — and moves with the name, its live tmux sessions renamed after
it. `dir` is the folder every thread works in, `model` the pi model id or
pattern (`--model`) a thread runs on unless it names its own (empty = pi's
default), `label` a few words of the operator's beside the name. `color` ∈
`'' | red blue green yellow purple orange pink cyan` (kraken's palette, same
hexes); a card with no colour of its own wears it. `position` orders the tab
row; `closed_at` set = closed (off the row, its pis closed). `rev` guards
concurrent updates. A project has no state. What a job had and a project does
not stays in the table unread: `state`, `outcome`, `started_at`,
`finished_at`, `attention_at`, `lane_id`, `spec`, and `archived_at` /
`archived_name` (the jobs archived before v17 keep theirs, and are listed
nowhere; the unique index on slug is partial, `WHERE archived_at IS NULL`).

A **thread** is a `threads` row, cascading with its project: `id, job_id, name,
pi_session, tmux, started_at, created_at, state, outcome, finished_at,
archived_at, lane_id, model, color, updated_at, attention_at, opened_from,
issue_url, pr_urls`. `state` ∈ `'' | ready | working | blocked | done` (`''` =
not started, `ready` = pi open at its prompt with nothing sent yet; both
display as draft); `archived_at` set = in its project's archive drawer.
`updated_at` is the card's age: every write stamps it but the ring's.
`attention_at` is when the daemon moved it into blocked on its own and it has
not been opened since (0 otherwise). `opened_from` is the thread it was
forked from (0 = none). `issue_url` and `pr_urls` (a JSON array, `''` = none)
are its work, set by its pi. `closed_at` is from before v17 and unread. A
thread's files live in `<project dir>/t<id>/` (`session.jsonl`,
`status.json`; a first pi from before v14 keeps the project dir itself), which
is the `DRIVER_JOB_DIR` its pi runs with; `LookupThreadDir` resolves it to its
project and thread.

`PRAGMA user_version` tracks the schema. v2 rebuilt `jobs` for the `ready` state
(the `CHECK` on `state` cannot be altered in place); the migration runs with
foreign keys off, so dropping the old table does not cascade into `links`, and
restores `sqlite_sequence` afterwards, so a deleted job's id is never reused.
v3 dropped `links.label` and forgot the session scan offsets. v4 added
`jobs.name`, v5 `jobs.attention_at`, v8 `lanes(id, name, position,
created_at)` and `jobs.lane_id`, v9 `jobs.watching_at` (v13 dropped it with
the WATCHING column). v10 added `threads`. v12 added `jobs.own_attention_at`
and `threads.attention_at`. v14 moved each job's first pi into `threads`
("Every pi a tab" above). v15 added `threads.opened_from`, v16
`threads.issue_url` and `threads.pr_urls`. v17 added what a card and a
project need, and moved the jobs over ("Projects" above).

`lanes(id, name, position, created_at, job_id)` are a project's own columns
(`job_id` 0: the board-wide ones from before v17, unread). Its column order is
kv `board-columns:<job id>`.

`card_order(job_id, "column", position, thread_id)` holds the order of the
cards in each column of a project; the board emits each column's cards in
that order, unlisted ones first, oldest first. Every column reads in arrival
order: whenever a card enters one — the tick's state write, a new thread,
done, cancel, reactivate, unarchive — the daemon appends it to that column's
order (`AppendCard`: a no-op when a drag already listed it there, otherwise
out of every other column and onto the end). Cross-column drags do not
reorder the destination, so they count as arrivals too. A lane's order is
keyed `lane:<id>`; `AppendCard` leaves a parked card alone unless the column
is the one it is parked in, so the tick's state writes never pull it out.

`board_order`, `links` and `link_mentions` stay in the database and nothing
reads them.

`kv(key, value)` for daemon bookkeeping (column orders, model cache).

## Lifecycle

**New thread** (`POST /api/job/thread` new): refuse (409 with reason) when the
project is closed, its `dir` is not an existing directory, or `pi` / `tmux`
cannot be resolved. Then:

1. a `threads` row (`addThread`), stored `ready`, its dir `<project dir>/t<id>/`;
2. `tmux new-session -d -x 220 -y 50 -s drv-<slug>-<id>-t<id> -c <dir> -n <slug>-t<id> <cmd>`
   where `<cmd>` is a `sh` string:
   `env DRIVER_JOB_DIR='<thread dir>' DRIVER_JOB_SLUG='<slug>' DRIVER_SERVE='http://127.0.0.1:<port>' <pi> --session '<thread dir>/session.jsonl' --name '<name>' [--model '<model>'] -e '<home>/ext/driver.ts' <DRIVER_PI_FLAGS>`
   — no positional prompt: pi opens at its editor, and whatever is typed in the
   pane first is its first prompt; `<name>` is `<project> · <thread>` (the
   project's name alone for a thread named as it), so pi's footer reads as
   the board does; `<model>` is the thread's own, else the project's;
3. `tmux set-option -t <sess> @driver-job <slug>`;
   `tmux set-window-option -t <sess> remain-on-exit on` (a finished pi leaves a
   dead pane whose last screen the terminal can still show); `status off`;
4. store the thread's `tmux`, `pi_session`, `started_at`, and put its card
   last in DRAFT. The tick moves it to `working` when the extension reports
   pi running on that first message.

**Fork** (`POST /api/job/thread` fork): a new thread as above, on a copy of
its source's conversation: the session file into the fork's dir by
`pi.ForkSessionFinished` — the header line gets a fresh UUID v7 id and
timestamp and `parentSession` = the original's path, and the copy stops at
the source's finished work, so the entry tree holds and pi resumes it (pi's
own `--fork` writes the same shape; its code is not readable from the Nix
install, so driver writes the header itself) — ending with the `driver-fork`
note ("A new thread has context, not a job" above). It takes its source's
model and colour, not its issue and PRs (the copy's pi sets its own), and
`opened_from`. Stored `blocked` when there was a conversation to copy (pi
comes up on it waiting on you; hence the `blocked`-stays-`blocked` branch of
the starting grace below), else `ready`. The card goes right after its source
when they share a column (the column's shown order is written back with the
fork slotted in; a parked source's fork is parked with it), else last in its
own. A fork that fails halfway is removed again (tmux session, dir, row).

**Start** (a draft that is not started → ready; `POST /api/queue`): the launch
above on a fresh `session.jsonl` in the thread's dir; the conversation it had
before it was cancelled is kept beside it as `session-<time>.jsonl`.

**Stop** (working → blocked drag; `POST /api/stop`): `tmux send-keys -t <sess> Escape`
(pi: interrupt the current task). Writes no state; the next tick reads pi idle.

**Done** (`POST /api/done`): `tmux kill-session`; `state=done`,
`outcome=accepted`, `finished_at`, out of any lane, last in DONE. Reachable by
drag from blocked and by the overlay's button from ready, working or blocked
(for a thread that was never briefed it is the only way out: archive and
delete need done). The project's other threads are not touched.

**Kill / cancel** (`POST /api/kill`): kill the session; `state=''` (back to
not started), clear `started_at`, last in DRAFT. Works from ready, working,
blocked and done. The session file stays on disk.

**Reactivate** (done → working/blocked drags, or button; `POST /api/reactivate`):
the same launch with `--session` naming the thread's current `pi_session` (or
the file pi moved to — "State derivation"), so pi resumes the conversation;
`state=working` (the hold below absorbs the idle pi reports at
`session_start` before it picks the conversation back up).

**Retry** (`POST /api/retry`, RETRY in the overlay; the BLOCKED head's retry
posts it for every card that can be): the plan comes from the thread's tmux
liveness, status.json and conversation record (`planRetry`, shared with the
board's `retryable`). pi up, at its prompt (`idle`) and its last turn
ended in an error → `tmux send-keys -l continue` + Enter, what the operator
typed by hand after most failures; no state write, the tick moves the card
when pi starts on it. pi exited — a dead pane, or no session at all — → the
dead session is killed and the reactivate launch runs on the thread's current
`pi_session` in a fresh session (`new-session` takes the daemon's
environment, so a re-login's `SSH_AUTH_SOCK` is current, which
`respawn-pane` would not give). When the turn pi died in was unfinished (it
failed, or the record is pending: cut off before pi answered), `-- 'continue'`
is its first prompt and the thread is written `working` (ring off, last in
WORKING); otherwise pi comes back at its prompt and the thread stays blocked.
Anything else — pi answered and waits, a dialog, an interrupt you sent — is
refused: nothing to retry.

**Retry at start**: the threads of open projects that should have a pi
(ready, working or blocked) and whose pi is not live on the daemon's first
tick are retried by the daemon once each on the next tick, after its state
write; the log reads `<slug> · <thread>: brought back — its pi was gone when
driver started`, or `not brought back: <refusal>`. A thread whose pi comes
back first (a RETRY by hand) or which leaves the open states is dropped from
the set. A pi that exits while the daemon runs is left to you.

**Archive / unarchive / delete**: kraken semantics, for a thread. Archive only
from done; delete only when archived (its row and its own dir go; a first pi's
dir from before v14 is the project's and stays); both refuse while it has a
live tmux session. Each tick also archives every thread of an open project
that has been done, untouched, for 24 hours (`updated_at` — the done write,
an unarchive or an edit restarts the day; one parked in a lane or with a live
session is left alone) and logs `<slug> · <thread>: archived — done for a
day`.

**Projects** (`POST /api/project`; "Projects" above): create, edit, order,
close, reopen, delete.

## State derivation (tick every 2s)

For every thread of every open project:

```
stored ''      → draft (not started: no session, no pane); not observed
stored done    → done; not observed
else (stored ready | working | blocked):
  live   := tmux session exists AND pane 0 not dead
  status := status.json (written by ext/driver.ts): {state, tool?, pid, session, ts}
  !live                              → blocked (reason "exited")
  status.state == ready              → ready (draft column; the card says "○ pi open")
  status.state == working            → working
  status.state ∈ idle|dialog|aborted → blocked (reason = state)
  no status.json yet                 → the stored ready/blocked, else working (pi "starting") if started_at < 120s ago,
                                       else blocked ("silent")
```

`ObserveThread` is that table; the tick and the board share it.

A `blocked` derived for a working thread must be observed on two consecutive ticks
before it is written (kraken's one-tick hold: it hides one-tick misreads and the
idle a resumed session reports at `session_start` before pi picks the conversation
back up). Ready → working is written at once: that is pi starting on the first
message. The write is a compare-and-set on the state the tick read
(`MoveThreadState`), so a verb that got there first wins. On a write to
`blocked` the daemon — unless the reason is `aborted`, an interrupt the
operator sent (Escape, STOP, the working → blocked drag) — sets
`attention_at`, which the board shows as a ring around the card until the
thread leaves blocked or the operator opens it (`POST /api/job/seen`, written
without touching `updated_at`, so it does not age the card), and posts a
notice when it had seen that pi up. A waiting thread whose pi then exits is
announced once more.

`ext/driver.ts` (loaded with `-e`; a no-op without `DRIVER_JOB_DIR`): writes
`status.json` atomically (tmp + rename) on `session_start` (`ready` when the
session branch holds no user message yet — a fresh thread at its prompt — else idle),
`agent_start` (working), `tool_execution_start/end` (tool name), `ui_prompt_start`
(dialog) / `ui_prompt_end`, `agent_settled` (idle when `ctx.isIdle()`, aborted when
`e.aborted`), `session_shutdown` with reason quit (exited; a reload, new,
resume or fork replaces the session and writes nothing, so it never reads as
a pi that died). With `DRIVER_SERVE` set it also
registers `driver_notes` (`action` read | append | replace, `text`), which
calls `/api/job/notes` with `job_dir` (docs/API.md), `driver_work` (`action`
show | issue | add_pr | remove_pr, `url`), which posts `/api/job/threads/work`
("A tab's work" above), and the threads' shared
context ("Threads: shared context" above): `before_agent_start` and
`turn_end` post `/api/job/threads/update` with `job_dir` and the ids the
branch holds, inject the answer as a `driver-peers` custom message, set the
`driver_work` system prompt section from the thread's work the answer carries
and, when the project has other threads, the `driver_threads` section;
`driver_threads` (`action` list | history | rename, `thread`, `name`) reads
`/api/job/threads` and `/api/job/threads/history` and posts
`/api/job/threads/rename`. On `resources_discover` it offers pi the skills
folder beside it (`ext/skills`). A daemon that does not
answer within 5s costs nothing but the update. Its parameters are plain
JSON Schema and it imports nothing but Node built-ins, so `node --test` loads
the file outside pi. Type import:
`import type { ExtensionAPI } from "@earendil-works/pi-coding-agent";`.

**Following pi's session file.** pi can leave the file it was launched on
without leaving the thread: its `/fork` (a new session holding the branch up to
the chosen message, which the operator then re-sends) and `/new` both create
`<timestamp>_<id>.jsonl` beside it — `--session` pins only the first file — and
`/resume` switches to any file. `status.json`'s `session` names the file pi is
writing. Each tick, when that is another regular file in the thread's dir, the
thread follows: its `pi_session` moves (the record, reactivate and fork all read
it), and the daemon logs `<slug> · <thread>: pi moved to <file>`. A file outside the thread's dir is not followed — the thread's
dir is `pi_session`'s directory — and is logged once; a file pi has not written yet (a
`/new` before its first message) is picked up on a later tick. Until 2026-10-29
a `/fork` inside pi froze the record and reactivate on the
abandoned `session.jsonl`.

## Conversation record

`GET /api/job/conversation` derives the overlay's record from the thread's
current session file (`pi_session`, which the tick keeps on the file pi is
writing — "State derivation") on request, cached on the file's path, size and
mtime, so the overlay's 3-second poll re-reads a session only when pi appended
to it or moved (`rev` is the size-and-mtime stamp; the SPA keeps its rendered
list while it does not change). The entries read are those
on the branch of the file's last entry: every entry names its parent, and a
`/tree` jump leaves the abandoned branch in the file, off the path. Walking that
path, every `message` of role `user` is a row of yours (its text blocks,
newline-joined), and each turn — a user message and everything up to the next
one — adds at most one row of pi's: its last `assistant` message, provided that
message's `stopReason` is not a mid-turn one (`toolUse`, `pending`, `deferred`).
`stop` and `length` are answers (`length` marked as cut off); `aborted` and
`error` are rows carrying whatever partial text there was, marked with the
reason (and pi's `errorMessage`). A turn whose last assistant message asked for
tools gets no row — pi was steered with a further message mid-turn, or was cut
off before answering; when that is the LAST turn the record is `pending`, and
the panel's closing row says "working…", "asking you something in the pane" or
"stopped before answering" from the thread's pi state. `system` messages,
`custom_message` entries (extensions'), tool results, thinking blocks and every
non-message entry are skipped. pi's rows render as markdown (react-markdown
with GitHub flavour: tables, task lists, strikethrough, bare URLs linked; a
single newline is a line break, as in the pane; raw HTML shows as text, never
as markup; only http(s) targets become links, opening in the browser like every
link on the board). Your rows stay as typed, their URLs anchors. Each row is a card clamped to six lines (`--convo-clamp`) while its
body overflows that — measured after layout and on resize, so a short card is
just a card — with a fade and a "more" mark; a click anywhere on it but a link
or a selection opens it whole (scrolled to its top) and closes it again. The
record has the sidebar's top to itself: CONVERSATION and NOTES are two tabs
in its head over one space (the conversation by default), both panels staying
mounted — the notes keep unsaved typing and the record its scroll — with the
one not shown hidden.

## Terminal

`GET /api/term?slug=<slug>&thread=<id>` upgrades to a websocket. The server starts
`tmux attach-session -t <sess>` on a pty (`TERM=xterm-256color`,
`COLORTERM=truecolor`) sized from the first resize message, then pumps bytes both
ways. Wire: **binary frames** carry terminal bytes in both directions; **text
frames** are JSON control messages, today only `{"type":"resize","cols":N,"rows":N}`
from the client. Closing the socket kills the attach process (the tmux session
lives on). Because tmux's `window-size` is `latest` on this machine, the newest
client's size wins; the bridge does not fight other attached clients.

Keys go through xterm untouched except ⌘← / ⌘→ and ⌘⌫: xterm has no sequence for a
⌘-arrow and drops it (WebKit then moves the caret of xterm's hidden textarea),
so the pane sends what the Home / End keys send instead (`ESC [ H` / `ESC [ F`,
or `ESC O H` / `ESC O F` in application cursor keys mode — `lib/paneKeys.ts`).
tmux knows both forms and pi binds `home` / `end` to its editor's line start /
line end, so the macOS line jumps work in pi. ⌘⌫, which xterm sends as a plain
backspace, deletes the whole line: End, then Ctrl+U (pi's delete to line
start) — on an empty line Ctrl+U joins it to the line above, so the line goes
either way. Other modifiers (⌥-arrows for words, ⇧) are left to xterm.

URLs in the pane — plain text found by xterm's web-links addon, and OSC 8
hyperlinks — open in the browser on ⌘-click through `window.open(url, "_blank")`.
Both addons' default activation opens an *empty* window first and then sets its
location; in the shell that arrives as `about:blank`, which LaunchServices
answers with "The application can't be opened. -50" while the link never opens.
The shell also ignores anything but an http(s) URL in `createWebViewWith`.

## Board rules (kraken's, trimmed)

The tabs under the top bar are the open projects (`ProjectTabs`); the board
is the one in view's, asked for by slug (`GET /api/board?project=`) and
remembered by the browser (`driver.project`), as is the card each project was
left open on (`driver.card:<slug>`) and which of its columns are folded. A
tab switched to shows the cards it had last time at once and the daemon's
answer when it lands.

Bucketing: archived → drawer; else `lane` names the column when set, else
`state` does (`''`/`ready`/unknown → draft). Same-column drop → `POST
/api/reorder {slug, column, threads}` (full column, optimistic). Every column
is in arrival order (above); a card that turned blocked on its own wears a
ring until it is opened, and its project's tab with it. Cross-column moves:

| from → to | action |
|---|---|
| draft → working | not started: start (`/api/queue`); the card shows a spinner while the request runs and a 409 returns it with the reason in a toast. pi already open (`ready`): just open the card — brief it in the pane and pi moves it |
| working → blocked | `/api/stop` |
| blocked → done | `/api/done` |
| blocked → working | open the card (go talk to it in the pane); no write |
| done → working, done → blocked | `/api/reactivate` |
| done → archive drawer | `/api/archive` |
| anything → a lane | `/api/job/lane {lane: id}`; no state change |
| a lane → the column the card's state names | `/api/job/lane {lane: 0}`; only that column lights up |
| anything else | no-op |

Every one of them names the project and the thread (`{slug, thread}`).

Card click → the card's overlay, one thread: head (name + rename, `in
<project>`, fork, its colour swatch, its issue and open PRs, the project's
folder, actions: retry / start / stop / review / watch / done / cancel /
reactivate / archive by state), body = the pane for every opened thread (pi
at its prompt, working, blocked, done) or the launch form for one that is
not started (model datalist, START), sidebar = the conversation record with
the project's notes (autosaved) a tab away.
NEW THREAD takes a name and a model and opens the thread itself
(`/api/job/thread` new), so the overlay it opens is already on the pane; `+`
on the tab row takes a project's name, folder and model (`/api/project`
create, with the project in view as `like`).

Keys, all on the document so the pane and the sidebar both hear them:
⌘⇧] / ⌘⇧[ the next / previous project, ⌘T a project named by default,
⌘⇧T the project closed last (the tab row's); ⌘N NEW THREAD, ⌘D a fork of
the open card named by default, ⌘] / ⌘[ the next / previous card in board
order, ⌘K the palette from anywhere, over whatever is open (ctrl-K too
while nothing is, since in the pane it is pi's), ⌘W whatever is on top —
the palette, a dialog, the open card, and on a bare board the project in
view, which asks first while one of its threads works. Escape closes the
palette first (its escape layer sits above the card's), a pick closes it
and lands on the card, or switches to the project picked. ⌘-click on a card
skips the overlay and posts `/api/job/open` (the project's folder in the
editor); the overlay's folder label answers the same gesture. A clicked
notification names a project and a thread: the app switches to the one and
opens the other.
