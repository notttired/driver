// Wire types — a one-to-one mirror of docs/API.md. Nothing here is derived or
// decorated; the UI's own shapes live beside the code that needs them.

export type JobState = "draft" | "working" | "blocked" | "done";

/** The pi-derived session state (DESIGN.md "state derivation"). Open on the
 *  wire — the daemon may grow a value before this list does, so readers treat
 *  anything unlisted as "working"/"needs you" by column rather than failing.
 *  "ready" is pi open at its prompt with nothing sent yet: a draft that has
 *  its pane. A not-started draft carries no `pi` at all. */
export type PiState =
  | "starting"
  | "ready"
  | "working"
  | "idle"
  | "dialog"
  | "aborted"
  | "exited"
  | "silent";

export interface WebPi {
  state: PiState | string;
  tool?: string;
  reason?: string;
  error?: string;
  /** unix seconds */
  ts: number;
}

export interface ProjectCounts {
  draft: number;
  working: number;
  blocked: number;
  done: number;
}

export interface WebProject {
  slug: string;
  name: string;
  label?: string;
  color?: string;
  dir: string;
  model?: string;
  has_notes: boolean;
  counts: ProjectCounts;
  attention?: boolean;
}

/** One thread of the project in view: a pi of its own, shown as a card. */
export interface WebCard {
  /** the thread's id */
  id: number;
  name: string;
  state: JobState;
  opened: boolean;
  outcome?: string;
  live: boolean;
  pi?: WebPi;
  model?: string;
  color?: string;
  /** unix seconds */
  started_at?: number;
  /** unix seconds */
  finished_at?: number;
  /** unix seconds */
  mtime: number;
  archived?: boolean;
  /** turned blocked on its own (pi idle, asking, exited, silent) and not opened since: the card wears a ring */
  attention?: boolean;
  retryable?: boolean;
  /** the lane (a column of your own) the board shows it in; absent = the column its state names */
  lane?: number;
  /** the issue the thread works on (any link), set by its pi */
  issue?: string;
  /** its open pull requests (any host), set by its pi */
  prs?: string[];
  from?: number;
}

export interface WebLane {
  id: number;
  name: string;
}

export interface WebDaemon {
  pid: number;
  /** unix seconds */
  started_at: number;
  /** unix seconds */
  last_tick: number;
  live: number;
  last_error?: string;
}

export interface WebBoard {
  daemon: WebDaemon;
  daemon_ok: boolean;
  projects: WebProject[];
  project: string;
  threads: WebCard[];
  /** your own columns */
  lanes: WebLane[];
  /** every column's key — draft, working, blocked, done and lane:<id> — in display order */
  columns: string[];
  closed: number;
  contract: number;
  operator: string;
  default_dir: string;
}

/** GET /api/job/conversation: the overlay's record of a session — what you
 *  typed and pi's final answer to each message. */
export type MessageRole = "user" | "assistant";

export interface WebMessage {
  role: MessageRole;
  /** text blocks newline-joined; "" for an interrupted turn that said nothing */
  text: string;
  /** unix seconds; absent when the entry carried no time */
  ts?: number;
  /** assistant only: how the turn ended when not with an answer of pi's own
   *  choosing. Open on the wire — an unlisted value is shown as it reads. */
  end?: "length" | "aborted" | "error" | string;
  /** end === "error": what failed */
  error?: string;
}

export interface WebConversation {
  /** in conversation order, never null */
  messages: WebMessage[];
  /** the last turn still awaits pi's final answer */
  pending: boolean;
  /** changes when the record does; equal revs are equal records */
  rev: string;
}

export interface HealthResponse {
  ok: boolean;
  pid: number;
  version: string;
  contract: number;
}

export interface OkResponse {
  ok: true;
}

export interface ProjectResult extends OkResponse {
  slug: string;
}

export interface AddLaneResult extends OkResponse {
  lane: WebLane;
}

export interface ThreadResult extends OkResponse {
  thread: WebCard;
}

export interface DirsResponse {
  dirs: string[];
}

export interface ModelEntry {
  provider: string;
  id: string;
}

export interface ModelsResponse {
  models: ModelEntry[];
  default: string;
}

/** GET /api/context/browser: the browser's front tab, and how it reads as a paste */
export interface BrowserContext {
  url: string;
  title: string;
  text: string;
  selected: boolean;
  prompt: string;
}

/** GET /api/settings */
export interface SettingsInfo {
  version: string;
  binary: string;
  home: string;
  browser: string;
  serve: string;
}

export interface FolderProbe {
  name: string;
  state: "ok" | "denied" | "missing" | string;
}

export interface FoldersProbeResult {
  folders: FolderProbe[];
}

export interface BrowserProbeResult {
  ok: boolean;
  error?: string;
  title?: string;
  url?: string;
  /** the page's text (or a selection) came through: JavaScript from Apple events is on */
  text?: boolean;
  selected?: boolean;
}
