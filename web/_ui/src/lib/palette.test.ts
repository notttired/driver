import { describe, expect, it } from "vitest";

import { searchPalette } from "./palette.ts";
import { makeCard, makeProject } from "../test/fixtures.ts";
import type { WebCard, WebLane, WebProject } from "./types.ts";

const NOW = Math.floor(Date.now() / 1000);
const lanes: WebLane[] = [{ id: 3, name: "Awaiting Review" }];
const projects: WebProject[] = [
  makeProject({ slug: "search", name: "Search", dir: "/Users/me/src/search", model: "claude-opus-5-5" }),
  makeProject({ slug: "payments", name: "Payments", label: "Externally Blocked", dir: "/Users/me/src/pay", counts: { draft: 0, working: 1, blocked: 2, done: 0 } }),
  makeProject({ slug: "er-verifier", name: "ER Verifier", dir: "/Users/me/src/er", counts: { draft: 0, working: 0, blocked: 1, done: 0 } }),
];
const cards: WebCard[] = [
  makeCard({ id: 1, name: "Stripe webhooks retry", state: "draft" }),
  makeCard({ id: 3, name: "reindex", state: "working", live: true, pi: { state: "working", tool: "bash", ts: NOW }, prs: ["https://github.com/acme/search/pull/482"] }),
  makeCard({ id: 4, name: "CI flake", state: "blocked", live: true, model: "claude-sonnet-4-5", pi: { state: "idle", reason: "idle", ts: NOW } }),
  makeCard({ id: 5, name: "onboarding copy", state: "blocked", live: true, pi: { state: "idle", ts: NOW }, lane: 3 }),
  makeCard({ id: 6, name: "rate-limits", state: "done" }),
  makeCard({ id: 7, name: "spike graphql", state: "done", archived: true }),
];
const search = (q: string) => searchPalette({ cards, lanes, projects, project: "search" }, q);
const titles = (q: string) => search(q).map((i) => i.title);

describe("searchPalette", () => {
  it("lists every card of the project in view in board order, archived last, then the other open projects, when nothing is typed", () => {
    const items = search("");
    expect(items.map((i) => i.key)).toEqual(["t1", "t3", "t4", "t5", "t6", "t7", "p:payments", "p:er-verifier"]);
    expect(items[1]).toMatchObject({ thread: 3, title: "reindex", column: "WORKING" });
    expect(items[1]!.token.text).toBe("● working");
    expect(items[1]!.token.detail).toBe("⚙ bash");
    expect(items[2]!.token.text).toBe("⚑ needs you");
    expect(items[3]!.column).toBe("Awaiting Review");
    expect(items[5]).toMatchObject({ title: "spike graphql", column: "ARCHIVED" });
    expect(items[5]!.token.text).toBe("■ archived");
    expect(items[6]).toMatchObject({ project: "payments", thread: 0, title: "Payments", subtitle: "Externally Blocked · pay", column: "PROJECT" });
    expect(items[6]!.token.text).toBe("● 1 working");
    expect(items[7]!.token.text).toBe("⚑ 1 need you");
  });

  it("matches names first, by prefix before by piece", () => {
    expect(titles("stripe")).toEqual(["Stripe webhooks retry"]);
    expect(titles("limits")[0]).toBe("rate-limits");
    expect(titles("re").slice(0, 2)).toEqual(["reindex", "Stripe webhooks retry"]);
  });

  it("searches what the board shows: a thread's issue and PRs, model, column, lane, state, tool", () => {
    expect(titles("pull/482")).toEqual(["reindex"]);
    expect(titles("sonnet")).toEqual(["CI flake"]);
    expect(titles("awaiting")).toEqual(["onboarding copy"]);
    expect(titles("needs you")).toEqual(["CI flake", "onboarding copy"]);
    expect(titles("blocked")).toEqual(["Payments", "CI flake", "onboarding copy"]);
    expect(titles("bash")).toEqual(["reindex"]);
    expect(titles("archived")).toEqual(["spike graphql"]);
    expect(titles("nothing-like-this")).toEqual([]);
  });

  it("finds another project by its name, its label or its folder", () => {
    expect(titles("payments")).toEqual(["Payments"]);
    expect(titles("verifier")).toEqual(["ER Verifier"]);
    expect(titles("externally")).toEqual(["Payments"]);
    expect(titles("src/er")).toEqual(["ER Verifier"]);
    expect(titles("opus")).toEqual([]);
  });

  it("says where a match outside the name came from", () => {
    const [hit] = search("pull/482");
    expect(hit!.why).toBe("github.com/acme/search/pull/482");
    const [dir] = search("src/pay");
    expect(dir!.why).toBe("/Users/me/src/pay");
    const [name] = search("stripe");
    expect(name!.why).toBeUndefined();
  });

  it("needs every word to match somewhere, and still finds a name by its initials or a word's letters in order", () => {
    expect(titles("reindex done")).toEqual([]);
    expect(titles("rate done")).toEqual(["rate-limits"]);
    expect(titles("swr")).toEqual(["Stripe webhooks retry"]);
    expect(titles("lmts")).toEqual(["rate-limits"]);
    expect(titles("sg")).toEqual(["spike graphql"]);
    expect(titles("ev")).toContain("ER Verifier");
  });
});
