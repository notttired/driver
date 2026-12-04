// A stand-in for `driver serve` on 127.0.0.1:7781 while the Go daemon is not
// running: two projects, their threads across the four columns plus one
// archived, the project and thread routes, and `{"ok":true}` for every other
// action. `/api/term` answers 409 before any upgrade, which the UI shows as
// the "session ended" banner.
//
//   npm run mock      (then `npm run dev` in another shell)

import http from "node:http";

const PORT = Number(process.env.PORT || 7781);
const now = () => Math.floor(Date.now() / 1000);
const DEFAULT_DIR = "/Users/me/src";
const STATES = ["draft", "working", "blocked", "done"];

let nextId = 1;
const card = (over) => ({ id: nextId++, state: "draft", opened: over.state !== undefined && over.state !== "draft", live: false, mtime: now() - 400, ...over });

const projects = [
  { slug: "search", name: "Search", dir: `${DEFAULT_DIR}/search`, model: "", color: "blue", notes: "Check the staging dashboard after.", lanes: [], columns: [...STATES], closed: false,
    threads: [
      card({ name: "stripe webhooks" }),
      card({ name: "flaky ci", model: "anthropic/claude-sonnet-4-5" }),
      card({ name: "reindex", state: "working", live: true, started_at: now() - 600, pi: { state: "working", tool: "bash", ts: now() - 5 }, issue: "https://github.com/acme/search/issues/480", prs: ["https://github.com/acme/search/pull/482"] }),
      card({ name: "onboarding copy", state: "blocked", live: true, started_at: now() - 7200, pi: { state: "idle", ts: now() - 1700 }, attention: true, issue: "https://linear.app/acme/issue/WEB-231" }),
      card({ name: "net flake", state: "blocked", live: true, started_at: now() - 3600, pi: { state: "idle", error: "Connection error.", ts: now() - 290 }, retryable: true }),
      card({ name: "rate limits", state: "done", color: "green", finished_at: now() - 86400, outcome: "accepted" }),
      card({ name: "spike graphql", state: "done", finished_at: now() - 400000, archived: true }),
    ] },
  { slug: "payments", name: "Payments", label: "Externally Blocked", dir: `${DEFAULT_DIR}/payments`, model: "anthropic/claude-opus-4-1", color: "", notes: "", lanes: [{ id: 9, name: "Parked" }], columns: [...STATES, "lane:9"], closed: false,
    threads: [
      card({ name: "refunds", state: "blocked", live: true, pi: { state: "idle", ts: now() - 30 } }),
      card({ name: "ledger", state: "blocked", live: true, pi: { state: "idle", ts: now() - 30 }, lane: 9 }),
    ] },
];

const open = () => projects.filter((p) => !p.closed);
const find = (slug) => projects.find((p) => p.slug === slug);
const slugify = (s) => s.toLowerCase().replace(/[^a-z0-9]+/g, "-").replace(/^-+|-+$/g, "");
const touch = (c, patch) => Object.assign(c, patch, { mtime: now() });

function tab(p) {
  const counts = { draft: 0, working: 0, blocked: 0, done: 0 };
  for (const c of p.threads) if (!c.archived && !c.lane) counts[c.state]++;
  return { slug: p.slug, name: p.name, label: p.label, color: p.color, dir: p.dir, model: p.model, has_notes: !!p.notes.trim(), counts, attention: p.threads.some((c) => c.attention && !c.archived) };
}

function board(asked) {
  const view = open().find((p) => p.slug === asked) ?? open()[0];
  const shown = view ? [...view.columns.flatMap((col) => view.threads.filter((c) => !c.archived && (c.lane ? `lane:${c.lane}` : c.state) === col)), ...view.threads.filter((c) => c.archived)] : [];
  return {
    daemon: { pid: process.pid, started_at: now() - 3600, last_tick: now(), live: open().flatMap((p) => p.threads).filter((c) => c.live).length },
    daemon_ok: true,
    projects: open().map(tab),
    project: view?.slug ?? "",
    threads: shown,
    lanes: view?.lanes ?? [],
    columns: view?.columns ?? STATES,
    closed: projects.length - open().length,
    contract: 2,
    operator: process.env.USER || "me",
    default_dir: DEFAULT_DIR,
  };
}

const send = (res, status, body) => {
  res.writeHead(status, { "content-type": "application/json", "cache-control": "no-cache" });
  res.end(JSON.stringify(body));
};
const err = (res, status, error) => send(res, status, { error });
const readBody = (req) => new Promise((resolve) => { let s = ""; req.on("data", (c) => (s += c)); req.on("end", () => { try { resolve(s ? JSON.parse(s) : {}); } catch { resolve({}); } }); });
const sleep = (ms) => new Promise((r) => setTimeout(r, ms));

function project(res, b) {
  if (b.op === "create") {
    const name = (b.name ?? "").trim() || `project ${projects.length + 1}`;
    const like = find(b.like);
    const made = { slug: slugify(name), name, dir: b.dir || DEFAULT_DIR, model: b.model ?? "", color: "", notes: "", lanes: [], columns: like ? like.columns.filter((c) => STATES.includes(c)) : [...STATES], closed: false, threads: [] };
    projects.push(made);
    return send(res, 200, { ok: true, slug: made.slug });
  }
  if (b.op === "order") {
    projects.sort((x, y) => (b.order ?? []).indexOf(x.slug) - (b.order ?? []).indexOf(y.slug));
    return send(res, 200, { ok: true });
  }
  const p = b.op === "reopen" && !b.slug ? projects.filter((x) => x.closed).at(-1) : find(b.slug);
  if (!p) return b.op === "reopen" ? err(res, 409, "no project is closed") : err(res, 404, "no such project");
  if (b.op === "edit") {
    if (b.name !== undefined) Object.assign(p, { name: b.name, slug: slugify(b.name) });
    for (const k of ["label", "color", "model"]) if (b[k] !== undefined) p[k] = b[k];
  } else if (b.op === "close") {
    if (open().length <= 1) return err(res, 409, `project ${p.slug} is the last one open — it stays`);
    p.closed = true;
  } else if (b.op === "reopen") p.closed = false;
  else if (b.op === "delete") projects.splice(projects.indexOf(p), 1);
  else return err(res, 400, "op must be create, edit, close, reopen, delete or order");
  return send(res, 200, { ok: true, slug: p.slug });
}

const server = http.createServer(async (req, res) => {
  const url = new URL(req.url, `http://127.0.0.1:${PORT}`);
  const p = url.pathname;
  console.log(req.method, p + url.search);
  if (req.method === "GET") {
    const q = url.searchParams;
    if (p === "/api/health") return send(res, 200, { ok: true, pid: process.pid, version: "mock", contract: 2 });
    if (p === "/api/board") return send(res, 200, board(q.get("project")));
    if (p === "/api/job/conversation") return send(res, 200, { messages: [], pending: false, rev: "0" });
    if (p === "/api/job/notes") { const pr = find(q.get("slug")); return pr ? send(res, 200, { text: pr.notes }) : err(res, 404, "no such project"); }
    if (p === "/api/dirs") { const typed = q.get("q") || DEFAULT_DIR + "/"; const base = typed.endsWith("/") ? typed : typed.slice(0, typed.lastIndexOf("/") + 1); const last = typed.slice(base.length); return send(res, 200, { dirs: ["payments", "platform", "search", "web", "gateway", "exports", "api", "pi-ext"].filter((d) => d.startsWith(last)).map((d) => base + d) }); }
    if (p === "/api/models") return send(res, 200, { models: [{ provider: "anthropic", id: "claude-sonnet-4-5" }, { provider: "anthropic", id: "claude-opus-4-1" }, { provider: "openai", id: "gpt-5" }], default: "anthropic/claude-sonnet-4-5" });
    if (p === "/api/term") return err(res, 409, "no live session");
    return err(res, 404, "not found");
  }
  if (req.method !== "POST") return err(res, 405, "method");
  const b = await readBody(req);
  if (p === "/api/project") return project(res, b);
  const pr = find(b.slug);
  if (!pr) return err(res, 404, "no such project");
  if (p === "/api/job/notes") { pr.notes = b.text ?? ""; return send(res, 200, { ok: true }); }
  if (p === "/api/reorder") { const ids = b.threads ?? []; pr.threads.sort((x, y) => (ids.indexOf(x.id) < 0 || ids.indexOf(y.id) < 0 ? 0 : ids.indexOf(x.id) - ids.indexOf(y.id))); return send(res, 200, { ok: true }); }
  if (p === "/api/columns") { pr.columns = b.columns ?? pr.columns; return send(res, 200, { ok: true }); }
  if (p === "/api/lanes") {
    if (b.op === "add") { const lane = { id: nextId++, name: b.name }; pr.lanes.push(lane); pr.columns.push(`lane:${lane.id}`); return send(res, 200, { ok: true, lane }); }
    const lane = pr.lanes.find((l) => l.id === b.id);
    if (!lane) return err(res, 404, "no such column");
    if (b.op === "rename") lane.name = b.name;
    else { pr.lanes.splice(pr.lanes.indexOf(lane), 1); pr.columns = pr.columns.filter((c) => c !== `lane:${lane.id}`); for (const c of pr.threads) if (c.lane === lane.id) c.lane = undefined; }
    return send(res, 200, { ok: true });
  }
  if (p === "/api/job/thread" && b.op === "new") {
    await sleep(800);
    const made = card({ name: (b.name ?? "").trim() || `thread ${pr.threads.length + 1}`, model: b.model || undefined, opened: true, live: true, pi: { state: "ready", ts: now() }, mtime: now() });
    pr.threads.push(made);
    return send(res, 200, { ok: true, thread: made });
  }
  const c = pr.threads.find((t) => t.id === (b.thread ?? b.id));
  if (!c) return err(res, b.thread || b.id ? 404 : 400, b.thread || b.id ? "no such thread" : "thread must be a thread id");
  switch (p) {
    case "/api/job/thread":
      if (b.op === "fork") { await sleep(800); const made = card({ name: (b.name ?? "").trim() || `thread ${pr.threads.length + 1}`, state: "blocked", live: true, pi: { state: "idle", ts: now() }, from: c.id, model: c.model, color: c.color, mtime: now() }); pr.threads.splice(pr.threads.indexOf(c) + 1, 0, made); return send(res, 200, { ok: true, thread: made }); }
      if (b.op === "rename") touch(c, { name: b.name });
      else if (b.op === "model") touch(c, { model: b.model || undefined });
      else return err(res, 400, "op must be new, fork, rename or model");
      break;
    case "/api/queue":
      if (c.opened) return err(res, 409, "already open");
      await sleep(1500);
      touch(c, { opened: true, live: true, started_at: now(), pi: { state: "ready", ts: now() } });
      break;
    case "/api/stop": if (!c.live) return err(res, 409, "no live session"); setTimeout(() => touch(c, { state: "blocked", pi: { state: "aborted", ts: now() } }), 800); break;
    case "/api/done": if (!c.opened || c.state === "done") return err(res, 409, "not started or done"); touch(c, { state: "done", live: false, lane: undefined, finished_at: now(), outcome: "accepted", attention: undefined, pi: undefined }); break;
    case "/api/kill": if (!c.opened) return err(res, 409, "not started"); touch(c, { state: "draft", opened: false, live: false, started_at: undefined, pi: undefined }); break;
    case "/api/retry": if (!c.retryable) return err(res, 409, "nothing to retry"); touch(c, { state: "working", live: true, retryable: undefined, pi: { state: "working", ts: now() } }); break;
    case "/api/reactivate": if (c.state !== "done") return err(res, 409, "not done"); await sleep(800); touch(c, { state: "working", live: true, pi: { state: "starting", ts: now() } }); break;
    case "/api/archive": if (c.state !== "done") return err(res, 409, "not done"); touch(c, { archived: true }); break;
    case "/api/unarchive": if (!c.archived) return err(res, 409, "not archived"); touch(c, { archived: undefined }); break;
    case "/api/delete": if (!c.archived) return err(res, 409, "not archived"); pr.threads.splice(pr.threads.indexOf(c), 1); break;
    case "/api/job/color": if (b.color && !["red", "blue", "green", "yellow", "purple", "orange", "pink", "cyan"].includes(b.color)) return err(res, 400, "unknown colour"); touch(c, { color: b.color || undefined }); break;
    case "/api/job/lane": c.lane = b.lane || undefined; break;
    case "/api/job/seen": c.attention = undefined; break;
    default: break;
  }
  return send(res, 200, { ok: true });
});

server.listen(PORT, "127.0.0.1", () => console.log(`mock driver api on http://127.0.0.1:${PORT}`));
