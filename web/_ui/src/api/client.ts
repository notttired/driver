// The daemon's HTTP surface (docs/API.md), typed end to end. Every non-2xx
// answer carries `{"error": string}`; that sentence IS the user-facing message,
// so ApiError keeps it verbatim and the status beside it.

import type {
  AddLaneResult,
  BrowserContext,
  BrowserProbeResult,
  FoldersProbeResult,
  DirsResponse,
  HealthResponse,
  ModelsResponse,
  OkResponse,
  ProjectResult,
  SettingsInfo,
  ThreadResult,
  WebBoard,
  WebConversation,
} from "../lib/types.ts";
import type { Column } from "../lib/columns.ts";

const BASE = "";

export class ApiError extends Error {
  readonly status: number;
  constructor(status: number, message: string) {
    super(message);
    this.name = "ApiError";
    this.status = status;
  }
}

async function parseError(res: Response): Promise<ApiError> {
  let msg = `${res.status} ${res.statusText}`.trim();
  try {
    const body = (await res.json()) as { error?: unknown };
    if (body && typeof body.error === "string" && body.error) msg = body.error;
  } catch {
    // not JSON — keep the status line
  }
  return new ApiError(res.status, msg);
}

export async function getJSON<T>(path: string, signal?: AbortSignal): Promise<T> {
  const res = await fetch(BASE + path, { signal, headers: { Accept: "application/json" } });
  if (!res.ok) throw await parseError(res);
  return (await res.json()) as T;
}

export interface PostOptions {
  signal?: AbortSignal;
  /** ms before the client gives up waiting. Default 15s. */
  timeoutMs?: number;
}

export class ApiTimeout extends Error {
  constructor(path: string) {
    super(`${path} is taking longer than expected`);
    this.name = "ApiTimeout";
  }
}

export async function postJSON<T = OkResponse>(
  path: string,
  body: unknown,
  opts: PostOptions = {},
): Promise<T> {
  const { signal, timeoutMs = 15_000 } = opts;
  const ac = new AbortController();
  const onOuter = () => ac.abort();
  signal?.addEventListener("abort", onOuter);
  let timedOut = false;
  const timer = window.setTimeout(() => {
    timedOut = true;
    ac.abort();
  }, timeoutMs);
  try {
    const res = await fetch(BASE + path, {
      method: "POST",
      headers: { "Content-Type": "application/json", Accept: "application/json" },
      body: JSON.stringify(body),
      signal: ac.signal,
    });
    if (!res.ok) throw await parseError(res);
    const text = await res.text();
    return (text ? JSON.parse(text) : { ok: true }) as T;
  } catch (e) {
    if (timedOut) throw new ApiTimeout(path);
    throw e;
  } finally {
    window.clearTimeout(timer);
    signal?.removeEventListener("abort", onOuter);
  }
}

// ------------------------------------------------------------------ reads

export const fetchHealth = (signal?: AbortSignal) =>
  getJSON<HealthResponse>("/api/health", signal);

export const fetchBoard = (project: string, signal?: AbortSignal) =>
  getJSON<WebBoard>(`/api/board?project=${encodeURIComponent(project)}`, signal);

export const fetchDirs = (q: string, signal?: AbortSignal) =>
  getJSON<DirsResponse>(`/api/dirs?q=${encodeURIComponent(q)}`, signal);

export const fetchModels = (signal?: AbortSignal) =>
  getJSON<ModelsResponse>("/api/models", signal);

/** The record of a thread's conversation: your messages and pi's final answers. */
export const fetchConversation = (slug: string, thread: number, signal?: AbortSignal) =>
  getJSON<WebConversation>(`/api/job/conversation?slug=${encodeURIComponent(slug)}&thread=${thread}`, signal);

// ---------------------------------------------- thread state transitions

export interface CardRef {
  slug: string;
  thread: number;
}

const cardAction =
  (path: string, opts?: PostOptions) =>
  ({ slug, thread }: CardRef): Promise<OkResponse> =>
    postJSON<OkResponse>(path, { slug, thread }, opts);

/** The submit URL. The drag table and the overlay's start button both post
 *  it, and the drag hook tells the submit apart from every other post by this
 *  string — so it has one spelling. */
export const SUBMIT_ENDPOINT = "/api/queue";

/** How long a start may hold before the client stops waiting (tmux + pi
 *  startup). A timeout is NOT a failed start — the caller refetches instead. */
export const SUBMIT_TIMEOUT_MS = 60_000;

/** START a draft: the server spawns tmux + pi before answering (seconds),
 *  and refuses with a 409 whose body carries the reason. */
export const startThread = cardAction(SUBMIT_ENDPOINT, { timeoutMs: SUBMIT_TIMEOUT_MS });
export const stopThread = cardAction("/api/stop");
export const doneThread = cardAction("/api/done");
/** "cancel": kill the session, back to draft. */
export const killThread = cardAction("/api/kill");
export const reactivateThread = cardAction("/api/reactivate", { timeoutMs: SUBMIT_TIMEOUT_MS });
export const retryThread = cardAction("/api/retry", { timeoutMs: SUBMIT_TIMEOUT_MS });
export const archiveThread = cardAction("/api/archive");
export const reviewThread = cardAction("/api/review");
export const watchThread = cardAction("/api/watch");
export const unarchiveThread = cardAction("/api/unarchive");
export const deleteThread = cardAction("/api/delete");
/** the operator is looking at the card: takes its ring off */
export const seenThread = cardAction("/api/job/seen");
/** ⌘-click on a card (or the overlay's dir): open the project's folder in the editor — VS Code unless DRIVER_EDITOR says otherwise. */
export const openProjectDir = (slug: string) => postJSON<OkResponse>("/api/job/open", { slug });

export const reorderColumn = (slug: string, column: Column, threads: readonly number[]) =>
  postJSON<OkResponse>("/api/reorder", { slug, column, threads });

/** The project's full column order, state columns and lanes alike. */
export const reorderColumns = (slug: string, columns: readonly Column[]) =>
  postJSON<OkResponse>("/api/columns", { slug, columns });

// ---------------------------------------------------------------- threads

const THREAD_ENDPOINT = "/api/job/thread";

export const newThread = (slug: string, name: string, model: string) =>
  postJSON<ThreadResult>(THREAD_ENDPOINT, { slug, op: "new", name, model }, { timeoutMs: SUBMIT_TIMEOUT_MS });
export const forkThread = ({ slug, thread }: CardRef, name: string) =>
  postJSON<ThreadResult>(THREAD_ENDPOINT, { slug, op: "fork", id: thread, name }, { timeoutMs: SUBMIT_TIMEOUT_MS });
export const renameThread = ({ slug, thread }: CardRef, name: string) =>
  postJSON<OkResponse>(THREAD_ENDPOINT, { slug, op: "rename", id: thread, name });
export const setThreadModel = ({ slug, thread }: CardRef, model: string) =>
  postJSON<OkResponse>(THREAD_ENDPOINT, { slug, op: "model", id: thread, model });

// --------------------------------------------------------------- projects

const PROJECT_ENDPOINT = "/api/project";

export interface NewProject {
  name?: string;
  dir?: string;
  model?: string;
  like?: string;
}

export interface ProjectEdit {
  name?: string;
  label?: string;
  color?: string;
  model?: string;
}

export const createProject = (body: NewProject) => postJSON<ProjectResult>(PROJECT_ENDPOINT, { op: "create", ...body });
export const editProject = (slug: string, edit: ProjectEdit) => postJSON<ProjectResult>(PROJECT_ENDPOINT, { op: "edit", slug, ...edit });
export const orderProjects = (order: readonly string[]) => postJSON<OkResponse>(PROJECT_ENDPOINT, { op: "order", order });
export const closeProject = (slug: string) => postJSON<ProjectResult>(PROJECT_ENDPOINT, { op: "close", slug });
export const reopenProject = (slug?: string) =>
  postJSON<ProjectResult>(PROJECT_ENDPOINT, { op: "reopen", slug: slug ?? "" }, { timeoutMs: SUBMIT_TIMEOUT_MS });

/** Put text into a thread's pi editor, nothing sent. */
export const pasteIntoThread = ({ slug, thread }: CardRef, text: string) =>
  postJSON<OkResponse>("/api/job/paste", { slug, thread, text });

/** The browser's front tab as a paste for pi. */
export const fetchBrowserContext = (signal?: AbortSignal) => getJSON<BrowserContext>("/api/context/browser", signal);

// --------------------------------------------------------------- settings

export const fetchSettings = (signal?: AbortSignal) => getJSON<SettingsInfo>("/api/settings", signal);
/** Try reading the protected folders from the daemon: any prompt macOS puts up is driver's, now. */
export const probeFolders = () => postJSON<FoldersProbeResult>("/api/settings/probe", { what: "folders" }, { timeoutMs: 120_000 });
/** Try reading the browser's front tab from the daemon. */
export const probeBrowser = () => postJSON<BrowserProbeResult>("/api/settings/probe", { what: "browser" }, { timeoutMs: 120_000 });
/** Open System Settings on a Privacy & Security pane, or show the binary in the Finder. */
export const openSystemPane = (pane: "full-disk-access" | "files" | "automation" | "binary") =>
  postJSON<OkResponse>("/api/settings/open", { pane });

// ------------------------------------------------------------------ lanes

export const addLane = (slug: string, name: string) => postJSON<AddLaneResult>("/api/lanes", { slug, op: "add", name });

export const renameLane = (slug: string, id: number, name: string) =>
  postJSON<OkResponse>("/api/lanes", { slug, op: "rename", id, name });

export const removeLane = (slug: string, id: number) => postJSON<OkResponse>("/api/lanes", { slug, op: "remove", id });

/** The lane endpoint; the drag table posts it for every drop into or out of a lane. */
export const LANE_ENDPOINT = "/api/job/lane";

/** Park a card in a lane; 0 returns it to the column its state names. */
export const setCardLane = ({ slug, thread }: CardRef, lane: number) => postJSON<OkResponse>(LANE_ENDPOINT, { slug, thread, lane });

// ----------------------------------------------------------- card fields

export const setCardColor = ({ slug, thread }: CardRef, color: string) =>
  postJSON<OkResponse>("/api/job/color", { slug, thread, color });

export const fetchProjectNotes = (slug: string, signal?: AbortSignal) =>
  getJSON<{ text: string }>(`/api/job/notes?slug=${encodeURIComponent(slug)}`, signal);

export const saveProjectNotes = (slug: string, text: string) =>
  postJSON<OkResponse>("/api/job/notes", { slug, text });
