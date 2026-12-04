import { cleanup, fireEvent, render, screen } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";

import { makeCard, makeProject } from "../../test/fixtures.ts";
import type { WebCard, WebLane, WebProject } from "../../lib/types.ts";
import { CommandPalette } from "./CommandPalette.tsx";

const NOW = Math.floor(Date.now() / 1000);
const lanes: WebLane[] = [{ id: 3, name: "Awaiting Review" }];
const projects: WebProject[] = [
  makeProject({ slug: "search", name: "Search", dir: "/Users/me/src/search" }),
  makeProject({ slug: "payments", name: "Payments", label: "Externally Blocked", dir: "/Users/me/src/pay" }),
];
const cards: WebCard[] = [
  makeCard({ id: 1, name: "Stripe webhooks retry", state: "draft" }),
  makeCard({ id: 3, name: "reindex", state: "working", live: true, pi: { state: "working", tool: "bash", ts: NOW }, prs: ["https://github.com/acme/search/pull/482"] }),
  makeCard({ id: 4, name: "CI flake", state: "blocked", live: true, pi: { state: "idle", reason: "idle", ts: NOW } }),
  makeCard({ id: 5, name: "onboarding copy", state: "blocked", live: true, pi: { state: "idle", ts: NOW }, lane: 3 }),
  makeCard({ id: 7, name: "spike graphql", state: "done", archived: true }),
];

const setup = (over: Partial<Parameters<typeof CommandPalette>[0]> = {}) => {
  const onPick = vi.fn();
  const onOpenDir = vi.fn();
  const onClose = vi.fn();
  render(<CommandPalette open cards={cards} lanes={lanes} projects={projects} project="search" onPick={onPick} onOpenDir={onOpenDir} onClose={onClose} {...over} />);
  return { onPick, onOpenDir, onClose, input: screen.getByRole("combobox") };
};
const rows = () => screen.getAllByRole("option");
const selected = () => screen.getAllByRole("option").find((o) => o.getAttribute("aria-selected") === "true");

describe("CommandPalette", () => {
  afterEach(cleanup);

  it("lists the threads of the project in view with their status, then the other open projects, focused on the input, the first row selected", () => {
    const { input } = setup();
    expect(document.activeElement).toBe(input);
    const all = rows();
    expect(all.map((r) => r.querySelector(".pal-title")?.textContent)).toEqual([
      "Stripe webhooks retry",
      "reindex",
      "CI flake",
      "onboarding copy",
      "spike graphql",
      "Payments",
    ]);
    expect(all[1]!.querySelector(".status")).toHaveTextContent("● working");
    expect(all[1]!.querySelector(".status")).toHaveTextContent("⚙ bash");
    expect(all[1]!.querySelector(".pal-col")).toHaveTextContent("WORKING");
    expect(all[2]!.querySelector(".status")).toHaveTextContent("⚑ needs you");
    expect(all[3]!.querySelector(".pal-col")).toHaveTextContent("Awaiting Review");
    expect(all[4]!.querySelector(".status")).toHaveTextContent("■ archived");
    expect(all[5]!.querySelector(".pal-col")).toHaveTextContent("PROJECT");
    expect(all[5]!.querySelector(".pal-sub")).toHaveTextContent("Externally Blocked · pay");
    expect(selected()).toBe(all[0]);
    expect(screen.getByText("6 rows")).toBeInTheDocument();
  });

  it("narrows as you type and says where a match came from", () => {
    const { input } = setup();
    fireEvent.change(input, { target: { value: "pull/482" } });
    expect(rows()).toHaveLength(1);
    expect(rows()[0]!.querySelector(".pal-why")).toHaveTextContent("github.com/acme/search/pull/482");
    expect(screen.getByText("1 of 6 rows")).toBeInTheDocument();
    fireEvent.change(input, { target: { value: "zzz" } });
    expect(screen.queryAllByRole("option")).toHaveLength(0);
    expect(screen.getByText(/nothing matches/)).toBeInTheDocument();
  });

  it("moves with the arrows, wraps, and opens the selected card on Enter", () => {
    const { input, onPick, onClose } = setup();
    fireEvent.keyDown(input, { key: "ArrowDown" });
    fireEvent.keyDown(input, { key: "ArrowDown" });
    expect(selected()).toBe(rows()[2]);
    fireEvent.keyDown(input, { key: "ArrowUp" });
    expect(selected()).toBe(rows()[1]);
    fireEvent.keyDown(input, { key: "ArrowUp" });
    fireEvent.keyDown(input, { key: "ArrowUp" });
    expect(selected()).toBe(rows()[5]);
    fireEvent.keyDown(input, { key: "ArrowUp" });
    fireEvent.keyDown(input, { key: "Enter" });
    expect(onPick).toHaveBeenCalledWith({ thread: 7, project: "" });
    expect(onClose).toHaveBeenCalled();
  });

  it("finds a thread of the project in view, and another project by its name; ⌘-Enter opens the folder instead", () => {
    const { input, onPick, onOpenDir } = setup();
    fireEvent.click(rows()[2]!);
    expect(onPick).toHaveBeenCalledWith({ thread: 4, project: "" });
    fireEvent.change(input, { target: { value: "paym" } });
    expect(rows()).toHaveLength(1);
    fireEvent.keyDown(input, { key: "Enter" });
    expect(onPick).toHaveBeenLastCalledWith({ thread: 0, project: "payments" });
    fireEvent.keyDown(input, { key: "Enter", metaKey: true });
    expect(onOpenDir).toHaveBeenLastCalledWith("payments");
    fireEvent.change(input, { target: { value: "stripe" } });
    fireEvent.keyDown(input, { key: "Enter", metaKey: true });
    expect(onOpenDir).toHaveBeenLastCalledWith("search");
  });

  it("goes back to the first row when the query changes", () => {
    const { input } = setup();
    fireEvent.keyDown(input, { key: "ArrowDown" });
    fireEvent.change(input, { target: { value: "s" } });
    expect(selected()).toBe(rows()[0]);
  });

  it("closes on Escape and on the scrim", () => {
    const { onClose } = setup();
    fireEvent.keyDown(document, { key: "Escape" });
    expect(onClose).toHaveBeenCalledTimes(1);
    fireEvent.click(document.getElementById("palette")!);
    expect(onClose).toHaveBeenCalledTimes(2);
  });

  it("renders nothing while closed", () => {
    render(<CommandPalette open={false} cards={cards} lanes={lanes} projects={projects} project="search" onPick={() => {}} onOpenDir={() => {}} onClose={() => {}} />);
    expect(screen.queryByRole("combobox")).toBeNull();
  });
});
