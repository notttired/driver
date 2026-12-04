import assert from "node:assert/strict";
import { existsSync, mkdtempSync, readFileSync } from "node:fs";
import { createServer, type IncomingMessage, type Server } from "node:http";
import type { AddressInfo } from "node:net";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { after, before, beforeEach, describe, it } from "node:test";

import driver from "./driver.ts";

type Seen = { method: string; url: string; body: unknown };
type Tool = {
  name: string;
  execute: (id: string, params: Record<string, unknown>, signal?: AbortSignal) => Promise<{ content: { type: string; text: string }[] }>;
};

const load = (env: Record<string, string | undefined>): Map<string, Tool> => {
  const saved = { ...process.env };
  Object.assign(process.env, env);
  for (const [k, v] of Object.entries(env)) if (v === undefined) delete process.env[k];
  const tools = new Map<string, Tool>();
  try {
    driver({ on() {}, registerTool: (t: Tool) => tools.set(t.name, t) } as never);
  } finally {
    process.env = saved;
  }
  return tools;
};

const text = (r: { content: { type: string; text: string }[] }) => r.content.map((c) => c.text).join("");

describe("driver_notes", () => {
  const jobDir = join(mkdtempSync(join(tmpdir(), "driver-ext-")), "my-job-7");
  let server: Server;
  let serve: string;
  let seen: Seen[] = [];
  let reply: { status: number; body: unknown } = { status: 200, body: { ok: true } };

  before(async () => {
    server = createServer(async (req: IncomingMessage, res) => {
      let raw = "";
      for await (const chunk of req) raw += chunk;
      seen.push({ method: req.method ?? "", url: req.url ?? "", body: raw ? JSON.parse(raw) : undefined });
      res.writeHead(reply.status, { "Content-Type": "application/json" });
      res.end(JSON.stringify(reply.body));
    });
    await new Promise<void>((r) => server.listen(0, "127.0.0.1", r));
    serve = `http://127.0.0.1:${(server.address() as AddressInfo).port}`;
  });
  after(() => server.close());
  beforeEach(() => {
    seen = [];
    reply = { status: 200, body: { ok: true } };
  });

  const tool = () => {
    const t = load({ DRIVER_JOB_DIR: jobDir, DRIVER_SERVE: serve }).get("driver_notes");
    assert.ok(t, "driver_notes is registered in a driver job");
    return t;
  };

  it("reads the notes of the job pi runs in", async () => {
    reply = { status: 200, body: { text: "check staging after the deploy" } };
    const out = await tool().execute("c1", { action: "read" });
    assert.equal(text(out), "check staging after the deploy");
    assert.deepEqual(seen, [{ method: "GET", url: `/api/job/notes?job_dir=${encodeURIComponent(jobDir)}`, body: undefined }]);
  });

  it("says so when there are none", async () => {
    reply = { status: 200, body: { text: "" } };
    assert.equal(text(await tool().execute("c1", { action: "read" })), "The notes are empty.");
  });

  it("adds to the end of the notes", async () => {
    const out = await tool().execute("c1", { action: "append", text: "PR: https://github.com/o/r/pull/7" });
    assert.equal(text(out), "Added to the notes.");
    assert.deepEqual(seen, [
      { method: "POST", url: "/api/job/notes", body: { job_dir: jobDir, op: "append", text: "PR: https://github.com/o/r/pull/7" } },
    ]);
  });

  it("rewrites the notes whole", async () => {
    const out = await tool().execute("c1", { action: "replace", text: "only this" });
    assert.equal(text(out), "The notes now read as given.");
    assert.deepEqual(seen, [{ method: "POST", url: "/api/job/notes", body: { job_dir: jobDir, op: "replace", text: "only this" } }]);
  });

  it("fails with the daemon's reason", async () => {
    reply = { status: 409, body: { error: "notes exceed 64000 characters" } };
    await assert.rejects(tool().execute("c1", { action: "append", text: "x" }), { message: "notes exceed 64000 characters" });
  });

  it("wants text to add or write", async () => {
    await assert.rejects(tool().execute("c1", { action: "append" }), { message: "append needs text" });
    await assert.rejects(tool().execute("c1", { action: "replace" }), { message: "replace needs text" });
    assert.deepEqual(seen, []);
  });

  it("is not there outside a driver job", () => {
    assert.equal(load({ DRIVER_JOB_DIR: undefined, DRIVER_SERVE: serve }).has("driver_notes"), false);
    assert.equal(load({ DRIVER_JOB_DIR: jobDir, DRIVER_SERVE: undefined }).has("driver_notes"), false);
  });
});

type Handler = (event: Record<string, unknown>, ctx: Record<string, unknown>) => unknown;

/** Loads the extension capturing its tools AND its event handlers. */
const loadAll = (env: Record<string, string | undefined>) => {
  const saved = { ...process.env };
  Object.assign(process.env, env);
  for (const [k, v] of Object.entries(env)) if (v === undefined) delete process.env[k];
  const tools = new Map<string, Tool>();
  const handlers = new Map<string, Handler[]>();
  const sessionNames: string[] = [];
  try {
    driver({
      on: (name: string, h: Handler) => handlers.set(name, [...(handlers.get(name) ?? []), h]),
      registerTool: (t: Tool) => tools.set(t.name, t),
      setSessionName: (name: string) => sessionNames.push(name),
    } as never);
  } finally {
    process.env = saved;
  }
  const fire = async (name: string, event: Record<string, unknown>, ctx: Record<string, unknown>) => {
    let out: unknown;
    for (const h of handlers.get(name) ?? []) out = (await h(event, ctx)) ?? out;
    return out as Record<string, unknown> | undefined;
  };
  return { tools, fire, sessionNames };
};

describe("threads: shared context", () => {
  const jobDir = join(mkdtempSync(join(tmpdir(), "driver-ext-")), "job-3", "t2");
  let server: Server;
  let serve: string;
  let seen: Seen[] = [];
  let reply: (url: string) => { status: number; body: unknown } = () => ({ status: 200, body: {} });

  before(async () => {
    server = createServer(async (req: IncomingMessage, res) => {
      let raw = "";
      for await (const chunk of req) raw += chunk;
      seen.push({ method: req.method ?? "", url: req.url ?? "", body: raw ? JSON.parse(raw) : undefined });
      const r = reply(req.url ?? "");
      res.writeHead(r.status, { "Content-Type": "application/json" });
      res.end(JSON.stringify(r.body));
    });
    await new Promise<void>((r) => server.listen(0, "127.0.0.1", r));
    serve = `http://127.0.0.1:${(server.address() as AddressInfo).port}`;
  });
  after(() => server.close());
  beforeEach(() => {
    seen = [];
    reply = () => ({ status: 200, body: {} });
  });

  const branch = [
    { type: "session", id: "h" },
    { type: "message", id: "u1", message: { role: "user", content: "Go." } },
    { type: "message", id: "a1", message: { role: "assistant", content: [] } },
    { type: "custom_message", id: "x1", customType: "driver-peers", content: "earlier", details: { carried: [{ thread: 0, entry: "u9" }, { thread: 0, entry: "a9" }] } },
    { type: "custom_message", id: "x2", customType: "other", content: "noise", details: { carried: [{ thread: 0, entry: "zz" }] } },
  ];
  const ctx = (extra: Record<string, unknown> = {}) => ({
    sessionManager: { getBranch: () => branch, getSessionFile: () => join(jobDir, "session.jsonl") },
    isIdle: () => true,
    ...extra,
  });
  const update = { text: "Context from the other threads…", carried: [{ thread: 1, entry: "u10" }], peers: 1, self: { id: 2, name: "CI", from: "Multi" } };

  it("asks the daemon what the other threads said, with what it already holds, and adds it to the prompt", async () => {
    reply = () => ({ status: 200, body: update });
    const { fire } = loadAll({ DRIVER_JOB_DIR: jobDir, DRIVER_SERVE: serve });
    const sections: Record<string, string> = {};
    const out = await fire("before_agent_start", { messageType: "user", prompt: "hi", systemPromptOptions: { sections } }, ctx());
    assert.deepEqual(seen.map((s) => [s.method, s.url]), [["POST", "/api/job/threads/update"]]);
    const body = seen[0]!.body as { job_dir: string; seen: string[] };
    assert.equal(body.job_dir, jobDir);
    assert.deepEqual([...body.seen].sort(), ["a1", "a9", "h", "u1", "u9", "x1", "x2"].sort(), "every id on the branch and every id the driver-peers messages carried");
    assert.deepEqual(out?.message, { customType: "driver-peers", content: update.text, display: true, details: { carried: update.carried } });
    assert.match(sections.driver_threads ?? "", /one of several threads of the same Driver project/);
    assert.match(sections.driver_threads ?? "", /"Context from the other threads of this project"/);
    assert.doesNotMatch(sections.driver_threads ?? "", /\bjob\b|\btab\b/);
    assert.match(sections.driver_threads ?? "", /git worktree/);
    assert.match(sections.driver_threads ?? "", /stop and tell the user/);
    assert.match(sections.driver_threads ?? "", /When the user tells you what this thread is for, name it with driver_threads rename/);
    assert.doesNotMatch(sections.driver_threads ?? "", /first tab keeps/);
    assert.match(sections.driver_threads ?? "", /You are thread "CI", opened from thread "Multi": the conversation before you were opened is Multi's, copied so you have its context\./);
    assert.match(sections.driver_threads ?? "", /Work done before you were opened belongs to the thread that did it/);
    assert.match(sections.driver_threads ?? "", /another thread's worktree/);
  });

  it("names a thread that was opened from none", async () => {
    reply = () => ({ status: 200, body: { ...update, self: { id: 1, name: "Multi" } } });
    const { fire } = loadAll({ DRIVER_JOB_DIR: jobDir, DRIVER_SERVE: serve });
    const sections: Record<string, string> = {};
    await fire("before_agent_start", { messageType: "user", prompt: "hi", systemPromptOptions: { sections } }, ctx());
    assert.match(sections.driver_threads ?? "", /You are thread "Multi"\./);
    assert.doesNotMatch(sections.driver_threads ?? "", /opened from/);
  });

  it("adds nothing when there is nothing new, and no rules when the job has one pi", async () => {
    reply = () => ({ status: 200, body: { text: "", carried: [], peers: 0 } });
    const { fire } = loadAll({ DRIVER_JOB_DIR: jobDir, DRIVER_SERVE: serve });
    const sections: Record<string, string> = {};
    const out = await fire("before_agent_start", { messageType: "user", prompt: "hi", systemPromptOptions: { sections } }, ctx());
    assert.equal(out?.message, undefined);
    assert.equal(sections.driver_threads, undefined);
  });

  it("tells every pi how to keep its tab's work, and a tab with an issue how to keep that issue current", async () => {
    reply = () => ({ status: 200, body: { text: "", carried: [], peers: 0 } });
    const { fire } = loadAll({ DRIVER_JOB_DIR: jobDir, DRIVER_SERVE: serve });
    const sections: Record<string, string> = {};
    await fire("before_agent_start", { messageType: "user", prompt: "hi", systemPromptOptions: { sections } }, ctx());
    assert.match(sections.driver_work ?? "", /When you start work on an issue, set it with driver_work/);
    assert.doesNotMatch(sections.driver_work ?? "", /This thread works on/);

    reply = () => ({ status: 200, body: { text: "", carried: [], peers: 0, issue: "https://github.com/o/r/issues/7", prs: ["https://github.com/o/r/pull/12"] } });
    const withIssue: Record<string, string> = {};
    await fire("before_agent_start", { messageType: "user", prompt: "hi", systemPromptOptions: { sections: withIssue } }, ctx());
    assert.match(withIssue.driver_work ?? "", /This thread works on https:\/\/github\.com\/o\/r\/issues\/7/);
    assert.match(withIssue.driver_work ?? "", /https:\/\/github\.com\/o\/r\/pull\/12/);
    assert.match(withIssue.driver_work ?? "", /never post what is already there/);
    const rules = withIssue.driver_work ?? "";
    assert.match(rules, /This issue is yours to keep current, whoever wrote it or is assigned to it/, "the tab's own issue needs no ask, whoever wrote it");
    assert.doesNotMatch(rules, /before editing the body of, or closing, an issue someone else wrote/);
    assert.match(rules, /Whenever what you know about it changes .*, update it in that turn, without being asked/);
    assert.match(rules, /tick the steps that are done and say where each open step stands/);
    assert.match(rules, /Whenever you edit it, for any reason, bring all of it up to date/);
    assert.match(rules, /When what you find differs from what you were told.*record what you found and say so/);
    assert.match(rules, /Ask the user first only before taking an issue assigned to someone else, touching an issue that is not this thread's, and assigning or mentioning anyone but the user/);
  });

  it("offers pi the skills Driver ships", async () => {
    const { fire } = loadAll({ DRIVER_JOB_DIR: jobDir, DRIVER_SERVE: serve });
    const out = (await fire("resources_discover", { reason: "startup", cwd: "/" }, ctx())) as { skillPaths?: string[] } | undefined;
    assert.equal(out?.skillPaths?.length, 1);
    assert.ok(existsSync(join(out!.skillPaths![0]!, "github-issues", "SKILL.md")), "the github-issues skill sits in the path pi is given");
  });

  it("hands pi the upkeep rules with the reply that sets an issue, so the take-over happens in that turn", async () => {
    reply = () => ({ status: 200, body: { ok: true, issue: "https://github.com/o/r/issues/7", prs: [] } });
    const { tools } = loadAll({ DRIVER_JOB_DIR: jobDir, DRIVER_SERVE: serve });
    const tool = tools.get("driver_work")!;
    const set = text(await tool.execute("c1", { action: "issue", url: "https://github.com/o/r/issues/7" }));
    assert.match(set, /^This thread's issue: https:\/\/github\.com\/o\/r\/issues\/7/);
    assert.match(set, /This thread works on https:\/\/github\.com\/o\/r\/issues\/7\. This issue is yours to keep current/);
    assert.match(set, /assign it to the user/);
    reply = () => ({ status: 200, body: { ok: true, issue: "https://github.com/o/r/issues/7", prs: ["https://github.com/o/r/pull/12"] } });
    assert.doesNotMatch(text(await tool.execute("c2", { action: "add_pr", url: "https://github.com/o/r/pull/12" })), /This issue is yours to keep current/);
    reply = () => ({ status: 200, body: { ok: true, issue: "", prs: [] } });
    assert.doesNotMatch(text(await tool.execute("c3", { action: "issue" })), /This issue is yours to keep current/);
  });

  it("gives pi the driver_work tool: the tab's issue and open PRs", async () => {
    reply = () => ({ status: 200, body: { ok: true, issue: "https://github.com/o/r/issues/7", prs: ["https://github.com/o/r/pull/12"] } });
    const { tools } = loadAll({ DRIVER_JOB_DIR: jobDir, DRIVER_SERVE: serve });
    const tool = tools.get("driver_work");
    assert.ok(tool, "driver_work is registered in a driver job");
    assert.equal(
      text(await tool.execute("c1", { action: "add_pr", url: "https://github.com/o/r/pull/12" })),
      "This thread's issue: https://github.com/o/r/issues/7\nIts open PRs:\n- https://github.com/o/r/pull/12",
    );
    assert.deepEqual(seen, [{ method: "POST", url: "/api/job/threads/work", body: { job_dir: jobDir, op: "add_pr", url: "https://github.com/o/r/pull/12" } }]);
    reply = () => ({ status: 200, body: { ok: true, issue: "", prs: [] } });
    assert.equal(text(await tool.execute("c2", { action: "show" })), "This thread has no issue and no open PRs.");
    await assert.rejects(tool.execute("c3", { action: "add_pr" }), { message: "add_pr needs a url" });
    reply = () => ({ status: 409, body: { error: "not one of this thread's PRs" } });
    await assert.rejects(tool.execute("c4", { action: "remove_pr", url: "https://x.io/pull/1" }), { message: "not one of this thread's PRs" });
  });

  it("keeps the rules once the job has threads, even with nothing new", async () => {
    reply = () => ({ status: 200, body: { text: "", carried: [], peers: 2 } });
    const { fire } = loadAll({ DRIVER_JOB_DIR: jobDir, DRIVER_SERVE: serve });
    const sections: Record<string, string> = {};
    await fire("before_agent_start", { messageType: "user", prompt: "hi", systemPromptOptions: { sections } }, ctx());
    assert.match(sections.driver_threads ?? "", /one of several threads/);
  });

  it("lets a run start when the daemon is unreachable", async () => {
    const { fire } = loadAll({ DRIVER_JOB_DIR: jobDir, DRIVER_SERVE: "http://127.0.0.1:1" });
    const out = await fire("before_agent_start", { messageType: "user", prompt: "hi", systemPromptOptions: { sections: {} } }, ctx());
    assert.equal(out?.message, undefined);
  });

  it("leaves runs started by other extensions' messages alone", async () => {
    reply = () => ({ status: 200, body: update });
    const { fire } = loadAll({ DRIVER_JOB_DIR: jobDir, DRIVER_SERVE: serve });
    const out = await fire("before_agent_start", { messageType: "custom", message: {}, systemPromptOptions: { sections: {} } }, ctx());
    assert.equal(out, undefined);
    assert.deepEqual(seen, []);
  });

  it("puts the update before a message of yours that was waiting for the turn to end", async () => {
    reply = () => ({ status: 200, body: update });
    const { fire } = loadAll({ DRIVER_JOB_DIR: jobDir, DRIVER_SERVE: serve });
    const prior = [{ type: "custom", customType: "x", data: 1 }];
    const out = await fire(
      "turn_end",
      { entries: prior, context: { pendingMessages: [{ role: "user", content: "and this" }] }, outcome: "completed" },
      ctx(),
    );
    assert.deepEqual(out?.entries, [...prior, { type: "custom_message", customType: "driver-peers", content: update.text, display: true, details: { carried: update.carried } }]);
  });

  it("does nothing at a turn's end when no message of yours is waiting", async () => {
    reply = () => ({ status: 200, body: update });
    const { fire } = loadAll({ DRIVER_JOB_DIR: jobDir, DRIVER_SERVE: serve });
    const out = await fire("turn_end", { entries: [], context: { pendingMessages: [] }, outcome: "completed" }, ctx());
    assert.equal(out, undefined);
    assert.deepEqual(seen, []);
  });

  it("gives pi the driver_threads tool: the list and any thread's history", async () => {
    reply = (url) =>
      url.startsWith("/api/job/threads/history")
        ? { status: 200, body: { text: "[10:00] user: Go.\n[10:01] assistant: Done." } }
        : { status: 200, body: { self: 2, threads: [{ id: 0, name: "Multi", state: "waiting" }, { id: 2, name: "CI", state: "working" }] } };
    const { tools } = loadAll({ DRIVER_JOB_DIR: jobDir, DRIVER_SERVE: serve });
    const tool = tools.get("driver_threads");
    assert.ok(tool, "driver_threads is registered in a driver job");
    assert.equal(text(await tool.execute("c1", { action: "list" })), "Threads of this project:\n- 0: Multi (waiting)\n- 2: CI (working) — you");
    assert.equal(text(await tool.execute("c2", { action: "history", thread: 0 })), "[10:00] user: Go.\n[10:01] assistant: Done.");
    assert.equal(seen[1]!.url, `/api/job/threads/history?job_dir=${encodeURIComponent(jobDir)}&thread=0`);
    await assert.rejects(tool.execute("c3", { action: "history" }), { message: "history needs a thread id" });
    reply = () => ({ status: 404, body: { error: "no such thread" } });
    await assert.rejects(tool.execute("c4", { action: "history", thread: 9 }), { message: "no such thread" });
  });

  it("lets a thread name its own tab, and pi's session with it", async () => {
    reply = () => ({ status: 200, body: { ok: true, name: "Topic E", pi_name: "Multi · Topic E" } });
    const { tools, sessionNames } = loadAll({ DRIVER_JOB_DIR: jobDir, DRIVER_SERVE: serve });
    const tool = tools.get("driver_threads")!;
    assert.equal(text(await tool.execute("c1", { action: "rename", name: "Topic E" })), 'Your thread is now named "Topic E".');
    assert.deepEqual(seen, [{ method: "POST", url: "/api/job/threads/rename", body: { job_dir: jobDir, name: "Topic E" } }]);
    assert.deepEqual(sessionNames, ["Multi · Topic E"]);
  });

  it("renames nothing without a name, or when the daemon refuses", async () => {
    const { tools, sessionNames } = loadAll({ DRIVER_JOB_DIR: jobDir, DRIVER_SERVE: serve });
    const tool = tools.get("driver_threads")!;
    await assert.rejects(tool.execute("c1", { action: "rename" }), { message: "rename needs a name" });
    assert.deepEqual(seen, []);
    reply = () => ({ status: 409, body: { error: "a thread needs a name" } });
    await assert.rejects(tool.execute("c2", { action: "rename", name: " " }), { message: "a thread needs a name" });
    assert.deepEqual(sessionNames, []);
  });
});

describe("status.json", () => {
  const jobDir = mkdtempSync(join(tmpdir(), "driver-status-"));
  const ctx = { sessionManager: { getBranch: () => [], getSessionFile: () => join(jobDir, "session.jsonl") }, isIdle: () => true };
  const state = () => (JSON.parse(readFileSync(join(jobDir, "status.json"), "utf8")) as { state: string }).state;

  it("reads exited only when pi quits, not while it replaces its session", async () => {
    const { fire } = loadAll({ DRIVER_JOB_DIR: jobDir, DRIVER_SERVE: undefined });
    await fire("session_start", { reason: "startup" }, ctx);
    for (const reason of ["reload", "new", "resume", "fork"]) {
      await fire("session_shutdown", { reason }, ctx);
      assert.equal(state(), "ready", `a ${reason} is not an exit`);
    }
    await fire("session_shutdown", { reason: "quit" }, ctx);
    assert.equal(state(), "exited");
    await fire("session_start", { reason: "startup" }, ctx);
    await fire("session_shutdown", {}, ctx);
    assert.equal(state(), "exited", "a pi that gives no reason is quitting");
  });
});
