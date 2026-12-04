import { act, cleanup, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";

const { createProject, editProject, orderProjects, closeProject, reopenProject } = vi.hoisted(() => ({
  createProject: vi.fn<(body: Record<string, string>) => Promise<{ ok: true; slug: string }>>(),
  editProject: vi.fn<(slug: string, edit: Record<string, string>) => Promise<{ ok: true; slug: string }>>(),
  orderProjects: vi.fn<(order: string[]) => Promise<{ ok: true }>>(),
  closeProject: vi.fn<(slug: string) => Promise<{ ok: true; slug: string }>>(),
  reopenProject: vi.fn<(slug?: string) => Promise<{ ok: true; slug: string }>>(),
}));
vi.mock("../../api/client.ts", async (original) => ({
  ...(await original<typeof import("../../api/client.ts")>()),
  createProject,
  editProject,
  orderProjects,
  closeProject,
  reopenProject,
}));

import { ProjectTabs, closeProjectNow, type ProjectTabsProps } from "./ProjectTabs.tsx";
import { makeProject } from "../../test/fixtures.ts";
import type { WebProject } from "../../lib/types.ts";

const projects: WebProject[] = [
  makeProject({ slug: "logan", name: "Logan", dir: "/Users/me/src/logan", model: "opus", counts: { draft: 1, working: 2, blocked: 3, done: 0 } }),
  makeProject({ slug: "er-verifier", name: "ER Verifier", label: "Awaiting Review", color: "blue", counts: { draft: 0, working: 0, blocked: 1, done: 4 }, attention: true }),
  makeProject({ slug: "tet", name: "tet", has_notes: true }),
];

const show = (over: Partial<ProjectTabsProps> = {}) =>
  render(<ProjectTabs projects={projects} current="er-verifier" onSelect={() => {}} onNew={() => {}} onToast={() => {}} {...over} />);
const names = () => screen.getAllByRole("tab").map((t) => t.querySelector(".project-name")?.textContent);
const key = (init: KeyboardEventInit) => fireEvent.keyDown(document, init);

afterEach(() => {
  cleanup();
  vi.restoreAllMocks();
  for (const f of [createProject, editProject, orderProjects, closeProject, reopenProject]) f.mockReset();
});

describe("ProjectTabs", () => {
  it("shows a tab per open project: its state, how many threads need you, its label and its ring, the one in view marked", () => {
    show();
    const tabs = screen.getAllByRole("tab");
    expect(names()).toEqual(["Logan", "ER Verifier", "tet"]);
    expect(tabs[1]).toHaveAttribute("aria-selected", "true");
    expect(tabs[0]).toHaveAttribute("aria-selected", "false");
    expect(tabs[0]!.querySelector(".thread-dot")).toHaveClass("status-working");
    expect(tabs[1]!.querySelector(".thread-dot")).toHaveClass("status-needs-you");
    expect(tabs[2]!.querySelector(".thread-dot")).toHaveClass("status-draft");
    expect(tabs[0]!.querySelector(".project-count")).toHaveTextContent("3");
    expect(tabs[1]!.querySelector(".project-count")).toHaveTextContent("1");
    expect(tabs[2]!.querySelector(".project-count")).toBeNull();
    expect(tabs[1]!.querySelector(".project-label")).toHaveTextContent("Awaiting Review");
    expect(tabs[0]!.querySelector(".project-label")).toBeNull();
    expect(tabs[1]).toHaveClass("attention");
    expect(tabs[0]).not.toHaveClass("attention");
    expect(tabs[0]!.getAttribute("title")).toMatch(/\/Users\/me\/src\/logan/);
    expect(tabs[0]!.getAttribute("title")).toMatch(/3 need you/);
  });

  it("selects a project on click, and + asks for a new one", () => {
    const onSelect = vi.fn();
    const onNew = vi.fn();
    show({ onSelect, onNew });
    fireEvent.click(screen.getByRole("tab", { name: /tet/ }));
    expect(onSelect).toHaveBeenCalledWith("tet");
    fireEvent.click(screen.getByTitle(/new project/));
    expect(onNew).toHaveBeenCalled();
  });

  it("closes a project from its ✕: at once when none of its threads is working, after asking when one is", async () => {
    closeProject.mockResolvedValue({ ok: true, slug: "tet" });
    const confirm = vi.spyOn(window, "confirm").mockReturnValue(false);
    const onChanged = vi.fn();
    show({ onChanged });
    fireEvent.click(screen.getByRole("button", { name: "close tet" }));
    await waitFor(() => expect(closeProject).toHaveBeenCalledWith("tet"));
    await waitFor(() => expect(onChanged).toHaveBeenCalled());
    expect(confirm).not.toHaveBeenCalled();

    fireEvent.click(screen.getByRole("button", { name: "close Logan" }));
    expect(confirm).toHaveBeenCalledWith(expect.stringMatching(/Close Logan\? 2 of its threads are working/));
    expect(closeProject).toHaveBeenCalledTimes(1);
    confirm.mockReturnValue(true);
    fireEvent.click(screen.getByRole("button", { name: "close Logan" }));
    await waitFor(() => expect(closeProject).toHaveBeenCalledWith("logan"));
  });

  it("says why when the daemon will not close it, and the last tab has no ✕", async () => {
    closeProject.mockRejectedValue(new Error("project tet is the last one open — it stays"));
    const onToast = vi.fn();
    closeProjectNow(projects[2]!, { onToast });
    await waitFor(() => expect(onToast).toHaveBeenCalledWith("tet: project tet is the last one open — it stays"));
    cleanup();
    render(<ProjectTabs projects={[projects[2]!]} current="tet" onSelect={() => {}} onNew={() => {}} onToast={() => {}} />);
    expect(screen.queryByRole("button", { name: "close tet" })).toBeNull();
  });

  it("edits a tab's name and label on double-click, posting only what changed", async () => {
    editProject.mockResolvedValue({ ok: true, slug: "er-checker" });
    const onChanged = vi.fn();
    const onSelect = vi.fn();
    show({ onChanged, onSelect });
    fireEvent.doubleClick(screen.getByRole("tab", { name: /ER Verifier/ }));
    const name = screen.getByLabelText("project name");
    const label = screen.getByLabelText("project label");
    expect(name).toHaveValue("ER Verifier");
    expect(label).toHaveValue("Awaiting Review");
    expect(screen.getByLabelText("project model")).toHaveValue("");
    fireEvent.change(name, { target: { value: "ER Checker" } });
    fireEvent.change(label, { target: { value: "" } });
    fireEvent.keyDown(label, { key: "Enter" });
    await waitFor(() => expect(editProject).toHaveBeenCalledWith("er-verifier", { name: "ER Checker", label: "" }));
    await waitFor(() => expect(onSelect).toHaveBeenCalledWith("er-checker"));
    expect(onChanged).toHaveBeenCalled();
    expect(screen.queryByLabelText("project name")).toBeNull();
  });

  it("keeps the row open with the daemon's reason, posts nothing when nothing changed, and drops the edit on Escape", async () => {
    editProject.mockRejectedValue(new Error("a project needs a name"));
    show();
    fireEvent.doubleClick(screen.getByRole("tab", { name: /Logan/ }));
    fireEvent.keyDown(screen.getByLabelText("project name"), { key: "Enter" });
    expect(editProject).not.toHaveBeenCalled();
    expect(screen.queryByLabelText("project name")).toBeNull();

    fireEvent.doubleClick(screen.getByRole("tab", { name: /Logan/ }));
    fireEvent.change(screen.getByLabelText("project model"), { target: { value: "sonnet" } });
    fireEvent.click(screen.getByRole("button", { name: "save" }));
    await waitFor(() => expect(editProject).toHaveBeenCalledWith("logan", { model: "sonnet" }));
    expect(await screen.findByText(/a project needs a name/)).toBeInTheDocument();
    fireEvent.keyDown(screen.getByLabelText("project name"), { key: "Escape" });
    expect(screen.queryByLabelText("project name")).toBeNull();
  });
});

describe("ProjectTabs keys", () => {
  it("⌘⇧] and ⌘⇧[ move to the next and previous project, wrapping around", () => {
    const onSelect = vi.fn();
    show({ onSelect });
    key({ code: "BracketRight", metaKey: true, shiftKey: true });
    expect(onSelect).toHaveBeenLastCalledWith("tet");
    key({ code: "BracketLeft", metaKey: true, shiftKey: true });
    expect(onSelect).toHaveBeenLastCalledWith("logan");
    cleanup();
    show({ onSelect, current: "tet" });
    key({ code: "BracketRight", metaKey: true, shiftKey: true });
    expect(onSelect).toHaveBeenLastCalledWith("logan");
  });

  it("leaves the brackets alone without both ⌘ and ⇧, and does nothing with one project", () => {
    const onSelect = vi.fn();
    show({ onSelect });
    key({ code: "BracketRight", metaKey: true });
    key({ code: "BracketRight", shiftKey: true });
    key({ code: "BracketRight", metaKey: true, shiftKey: true, altKey: true });
    expect(onSelect).not.toHaveBeenCalled();
    cleanup();
    render(<ProjectTabs projects={[projects[0]!]} current="logan" onSelect={onSelect} onNew={() => {}} onToast={() => {}} />);
    key({ code: "BracketRight", metaKey: true, shiftKey: true });
    expect(onSelect).not.toHaveBeenCalled();
  });

  it("⌘T makes a project with the columns of the one in view, no box to fill, and shows it", async () => {
    createProject.mockResolvedValue({ ok: true, slug: "project-4" });
    const onSelect = vi.fn();
    const onChanged = vi.fn().mockResolvedValue(undefined);
    show({ onSelect, onChanged });
    key({ key: "t", metaKey: true });
    await waitFor(() => expect(createProject).toHaveBeenCalledWith({ like: "er-verifier" }));
    await waitFor(() => expect(onSelect).toHaveBeenCalledWith("project-4"));
    expect(onChanged).toHaveBeenCalled();
  });

  it("⌘⇧T brings back the project closed last and shows it", async () => {
    reopenProject.mockResolvedValue({ ok: true, slug: "old" });
    const onSelect = vi.fn();
    show({ onSelect });
    key({ key: "T", metaKey: true, shiftKey: true });
    await waitFor(() => expect(reopenProject).toHaveBeenCalledWith());
    await waitFor(() => expect(onSelect).toHaveBeenCalledWith("old"));
    expect(createProject).not.toHaveBeenCalled();
  });

  it("tells you when the daemon refuses, and ignores ⌥⌘T and plain T", async () => {
    reopenProject.mockRejectedValue(new Error("no project is closed"));
    createProject.mockRejectedValue(new Error("dir is gone"));
    const onToast = vi.fn();
    show({ onToast });
    key({ key: "T", metaKey: true, shiftKey: true });
    await waitFor(() => expect(onToast).toHaveBeenCalledWith("reopen project: no project is closed"));
    key({ key: "t", metaKey: true });
    await waitFor(() => expect(onToast).toHaveBeenCalledWith("new project: dir is gone"));
    key({ key: "t", metaKey: true, altKey: true });
    key({ key: "t" });
    expect(createProject).toHaveBeenCalledTimes(1);
    expect(reopenProject).toHaveBeenCalledTimes(1);
  });
});

describe("ProjectTabs drag", () => {
  const layOut = () =>
    vi.spyOn(HTMLElement.prototype, "getBoundingClientRect").mockImplementation(function (this: HTMLElement) {
      const tabs = screen.queryAllByRole("tab");
      const at = tabs.indexOf(this);
      const left = at < 0 ? 0 : at * 100;
      const width = at < 0 ? 0 : 100;
      return { x: left, y: 0, left, top: 0, right: left + width, bottom: 20, width, height: 20, toJSON: () => ({}) } as DOMRect;
    });

  const drag = async (tab: HTMLElement, fromX: number, toX: number) => {
    fireEvent.mouseDown(tab, { button: 0, clientX: fromX, clientY: 10 });
    for (const x of [fromX + 10, (fromX + toX) / 2, toX]) {
      await act(async () => {
        fireEvent.mouseMove(document, { clientX: x, clientY: 10 });
      });
    }
    await act(async () => {
      fireEvent.mouseUp(document, { clientX: toX, clientY: 10 });
    });
  };

  it("moves a tab where it is dragged and saves the order", async () => {
    layOut();
    orderProjects.mockResolvedValue({ ok: true });
    const onChanged = vi.fn();
    const onSelect = vi.fn();
    show({ onChanged, onSelect });
    await drag(screen.getByRole("tab", { name: /Logan/ }), 50, 250);
    await waitFor(() => expect(orderProjects).toHaveBeenCalledWith(["er-verifier", "tet", "logan"]));
    await waitFor(() => expect(onChanged).toHaveBeenCalled());
    expect(onSelect).not.toHaveBeenCalled();
  });

  it("shows the new order at once, and puts it back with the reason when the daemon refuses", async () => {
    layOut();
    let refuse: (e: Error) => void = () => {};
    orderProjects.mockReturnValue(new Promise((_, reject) => (refuse = reject)));
    const onToast = vi.fn();
    show({ onToast });
    await drag(screen.getByRole("tab", { name: /tet/ }), 250, 50);
    await waitFor(() => expect(orderProjects).toHaveBeenCalledWith(["tet", "logan", "er-verifier"]));
    expect(names()).toEqual(["tet", "Logan", "ER Verifier"]);
    await act(async () => refuse(new Error("edited elsewhere")));
    await waitFor(() => expect(onToast).toHaveBeenCalledWith("move project: edited elsewhere"));
    expect(names()).toEqual(["Logan", "ER Verifier", "tet"]);
  });

  it("a click without a drag still selects the tab", async () => {
    await new Promise((r) => setTimeout(r, 60));
    layOut();
    const onSelect = vi.fn();
    show({ onSelect });
    const tab = screen.getByRole("tab", { name: /tet/ });
    fireEvent.mouseDown(tab, { button: 0, clientX: 250, clientY: 10 });
    fireEvent.mouseUp(document, { clientX: 250, clientY: 10 });
    fireEvent.click(tab);
    expect(onSelect).toHaveBeenCalledWith("tet");
    expect(orderProjects).not.toHaveBeenCalled();
  });
});
