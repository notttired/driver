import type { WebBoard, WebCard, WebDaemon, WebProject } from "../lib/types.ts";

const NOW = Math.floor(Date.now() / 1000);

export function makeDaemon(over: Partial<WebDaemon> = {}): WebDaemon {
  return { pid: 4242, started_at: NOW - 3600, last_tick: NOW - 2, live: 1, ...over };
}

let nextId = 1;

export function makeCard(over: Partial<WebCard> = {}): WebCard {
  const state = over.state ?? "draft";
  return {
    id: over.id ?? nextId++,
    name: "demo",
    state,
    opened: state !== "draft" || over.pi !== undefined,
    live: false,
    mtime: NOW - 300,
    ...over,
  };
}

export function makeProject(over: Partial<WebProject> = {}): WebProject {
  return {
    slug: "demo",
    name: "Demo",
    dir: "/Users/me/src/demo",
    has_notes: false,
    counts: { draft: 0, working: 0, blocked: 0, done: 0 },
    ...over,
  };
}

export function makeBoard(over: Partial<WebBoard> = {}): WebBoard {
  const projects = over.projects ?? [makeProject()];
  return {
    daemon: makeDaemon(),
    daemon_ok: true,
    projects,
    project: projects[0]?.slug ?? "",
    threads: [],
    lanes: [],
    columns: ["draft", "working", "blocked", "done"],
    closed: 0,
    contract: 2,
    operator: "me",
    default_dir: "/Users/me/src",
    ...over,
  };
}
