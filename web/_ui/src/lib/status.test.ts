import { describe, expect, it } from "vitest";

import { projectToken, statusToken } from "./status.ts";

describe("statusToken", () => {
  it("draft", () => {
    expect(statusToken({ state: "draft" })).toMatchObject({ text: "draft", variant: "draft" });
  });

  it("working: starting vs working, with the tool as detail", () => {
    expect(statusToken({ state: "working", pi: { state: "starting", ts: 1 } })).toMatchObject({
      text: "○ starting",
      variant: "starting",
    });
    expect(statusToken({ state: "working" })).toMatchObject({ text: "● working", variant: "working" });
    const t = statusToken({ state: "working", pi: { state: "working", tool: "bash", ts: 1 } });
    expect(t).toMatchObject({ text: "● working", variant: "working" });
    expect(t.detail).toBe("⚙ bash");
  });

  it("blocked: the pi state picks the word", () => {
    expect(statusToken({ state: "blocked", pi: { state: "dialog", ts: 1 } })).toMatchObject({
      text: "? dialog",
      variant: "dialog",
    });
    expect(statusToken({ state: "blocked", pi: { state: "exited", ts: 1 } })).toMatchObject({
      text: "✕ exited",
      variant: "exited",
    });
    expect(statusToken({ state: "blocked", pi: { state: "silent", ts: 1 } })).toMatchObject({
      text: "… silent",
      variant: "silent",
    });
    expect(statusToken({ state: "blocked", pi: { state: "aborted", ts: 1 } })).toMatchObject({
      text: "■ aborted",
      variant: "aborted",
    });
    expect(statusToken({ state: "blocked", pi: { state: "idle", ts: 1 } })).toMatchObject({
      text: "⚑ needs you",
      variant: "needs-you",
    });
    expect(statusToken({ state: "blocked" })).toMatchObject({ text: "⚑ needs you", variant: "needs-you" });
  });

  it("blocked on a failed turn: the error, cut short", () => {
    expect(statusToken({ state: "blocked", pi: { state: "idle", error: "Connection error.", ts: 1 } })).toMatchObject({
      text: "✗ Connection error",
      variant: "failed",
    });
    const long = statusToken({ state: "blocked", pi: { state: "idle", error: `400 {"type":"error","error":{"type":"invalid_request_error"}}`, ts: 1 } });
    expect(long.text).toBe(`✗ 400 {"type":"error","er…`);
    expect(long.title).toBe(`400 {"type":"error","error":{"type":"invalid_request_error"}}`);
    expect(statusToken({ state: "blocked", pi: { state: "exited", error: "Connection error.", ts: 1 } })).toMatchObject({
      text: "✕ exited",
      variant: "exited",
    });
  });

  it("done", () => {
    expect(statusToken({ state: "done" })).toMatchObject({ text: "✓ done", variant: "done" });
  });
});

describe("an opened draft", () => {
  it("shows pi at its prompt, or booting", () => {
    expect(statusToken({ state: "draft", pi: { state: "ready", ts: 1 } })).toMatchObject({ text: "○ pi open", variant: "ready" });
    expect(statusToken({ state: "draft", pi: { state: "starting", ts: 1 } })).toMatchObject({ text: "○ starting", variant: "starting" });
  });
});

describe("projectToken", () => {
  const counts = { draft: 0, working: 0, blocked: 0, done: 0 };
  it("says what a project's threads are doing: working before waiting on you, else nothing to say", () => {
    expect(projectToken({ counts: { ...counts, working: 2, blocked: 3 } })).toMatchObject({ variant: "working" });
    expect(projectToken({ counts: { ...counts, blocked: 3, done: 1 } })).toMatchObject({ variant: "needs-you" });
    expect(projectToken({ counts: { ...counts, draft: 2 } })).toMatchObject({ variant: "draft" });
    expect(projectToken({ counts: { ...counts, done: 4 } })).toMatchObject({ variant: "done" });
    expect(projectToken({ counts })).toMatchObject({ variant: "draft" });
  });
});
