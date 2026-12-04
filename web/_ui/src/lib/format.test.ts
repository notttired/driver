import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { age, bucketCards, cardColorVar, columnFor, columnOf, dirBase, isJobColor, jobColorVar, JOB_COLORS, nameColorVar } from "./format.ts";
import { makeCard, makeProject } from "../test/fixtures.ts";

describe("bucketCards", () => {
  it("routes archived cards to the drawer whatever their state, others by state", () => {
    const cards = [
      makeCard({ name: "a", state: "draft" }),
      makeCard({ name: "b", state: "working" }),
      makeCard({ name: "c", state: "blocked" }),
      makeCard({ name: "d", state: "done" }),
      makeCard({ name: "e", state: "done", archived: true }),
      makeCard({ name: "f", state: "working", archived: true }),
    ];
    const b = bucketCards(cards);
    expect(b.byColumn.draft.map((c) => c.name)).toEqual(["a"]);
    expect(b.byColumn.working.map((c) => c.name)).toEqual(["b"]);
    expect(b.byColumn.blocked.map((c) => c.name)).toEqual(["c"]);
    expect(b.byColumn.done.map((c) => c.name)).toEqual(["d"]);
    expect(b.archived.map((c) => c.name)).toEqual(["e", "f"]);
  });

  it("treats an empty or unknown state as draft and keeps payload order", () => {
    const cards = [
      makeCard({ name: "z", state: "" as "draft" }),
      makeCard({ name: "y", state: "weird" as "draft" }),
      makeCard({ name: "x", state: "draft" }),
    ];
    expect(bucketCards(cards).byColumn.draft.map((c) => c.name)).toEqual(["z", "y", "x"]);
    expect(columnFor("")).toBe("draft");
    expect(columnFor("nope")).toBe("draft");
    expect(columnFor("blocked")).toBe("blocked");
  });

  it("returns empty buckets for an empty board", () => {
    const b = bucketCards([]);
    expect(b.byColumn.draft).toEqual([]);
    expect(b.byColumn.done).toEqual([]);
    expect(b.archived).toEqual([]);
  });

  it("puts a parked card in its lane, whatever its state, and seeds an empty bucket per lane", () => {
    const cards = [
      makeCard({ name: "a", state: "working", lane: 3 }),
      makeCard({ name: "b", state: "working" }),
      makeCard({ name: "c", state: "done", lane: 3 }),
      makeCard({ name: "d", state: "done", lane: 3, archived: true }),
    ];
    const b = bucketCards(cards, [{ id: 3, name: "later" }, { id: 5, name: "review" }]);
    expect(b.byColumn["lane:3"]?.map((c) => c.name)).toEqual(["a", "c"]);
    expect(b.byColumn["lane:5"]).toEqual([]);
    expect(b.byColumn.working.map((c) => c.name)).toEqual(["b"]);
    expect(b.byColumn.done).toEqual([]);
    expect(b.archived.map((c) => c.name)).toEqual(["d"]);
    expect(bucketCards(cards).byColumn["lane:3"]?.map((c) => c.name)).toEqual(["a", "c"]);
    expect(columnOf(makeCard({ state: "blocked", lane: 7 }))).toBe("lane:7");
    expect(columnOf(makeCard({ state: "blocked" }))).toBe("blocked");
    expect(columnOf(makeCard({ state: "blocked", lane: 0 }))).toBe("blocked");
  });
});

describe("age", () => {
  beforeEach(() => {
    vi.useFakeTimers();
    vi.setSystemTime(new Date("2026-10-27T12:00:00Z"));
  });
  afterEach(() => vi.useRealTimers());

  it("formats unix seconds as s/m/h/d and blanks a missing timestamp", () => {
    const now = Math.floor(Date.now() / 1000);
    expect(age(now - 30)).toBe("30s");
    expect(age(now - 90)).toBe("1m");
    expect(age(now - 7200)).toBe("2h");
    expect(age(now - 3 * 86400)).toBe("3d");
    expect(age(now + 500)).toBe("0s");
    expect(age(0)).toBe("");
    expect(age(undefined)).toBe("");
  });
});

describe("dirBase / colours", () => {
  it("takes the last path component", () => {
    expect(dirBase("/Users/me/src/demo")).toBe("demo");
    expect(dirBase("/Users/me/src/demo/")).toBe("demo");
    expect(dirBase("")).toBe("");
    expect(dirBase(undefined)).toBe("");
  });

  it("maps a set job colour to its CSS variable and blanks everything else", () => {
    expect(jobColorVar({ color: "blue" })).toBe("var(--job-blue)");
    expect(jobColorVar({ color: "" })).toBe("");
    expect(jobColorVar({ color: "magenta" })).toBe("");
    expect(jobColorVar(undefined)).toBe("");
    expect(isJobColor("cyan")).toBe(true);
    expect(isJobColor("")).toBe(false);
  });

  it("a card wears its own colour, else its project's", () => {
    const project = makeProject({ color: "blue" });
    expect(cardColorVar(makeCard({ color: "red" }), project)).toBe("var(--job-red)");
    expect(cardColorVar(makeCard(), project)).toBe("var(--job-blue)");
    expect(cardColorVar(makeCard(), makeProject())).toBe("");
    expect(cardColorVar(makeCard({ color: "red" }), undefined)).toBe("var(--job-red)");
  });

  it("hashes a name to a stable palette colour", () => {
    const v = nameColorVar("payments");
    expect(v).toBe(nameColorVar("payments"));
    expect(JOB_COLORS.map((c) => `var(--job-${c})`)).toContain(v);
    expect(nameColorVar("")).toBe("");
  });
});
