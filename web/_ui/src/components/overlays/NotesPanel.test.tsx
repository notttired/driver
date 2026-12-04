import { cleanup, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";

const { fetchProjectNotes, saveProjectNotes } = vi.hoisted(() => ({
  fetchProjectNotes: vi.fn<(slug: string, signal?: AbortSignal) => Promise<{ text: string }>>(),
  saveProjectNotes: vi.fn<(slug: string, text: string) => Promise<{ ok: true }>>(),
}));
vi.mock("../../api/client.ts", () => ({ fetchProjectNotes, saveProjectNotes }));

import { NotesPanel } from "./NotesPanel.tsx";

const deferred = <T,>() => {
  let resolve!: (v: T) => void;
  const promise = new Promise<T>((r) => (resolve = r));
  return { promise, resolve };
};

describe("NotesPanel", () => {
  afterEach(() => {
    cleanup();
    fetchProjectNotes.mockReset();
    saveProjectNotes.mockReset();
  });

  it("shows what pi wrote to the notes while they are open, without saving it back", async () => {
    fetchProjectNotes.mockResolvedValue({ text: "mine\n\nfrom pi" });
    render(<NotesPanel slug="demo" initial="mine" />);
    await waitFor(() => expect(screen.getByRole("textbox")).toHaveValue("mine\n\nfrom pi"));
    expect(fetchProjectNotes).toHaveBeenCalledWith("demo", expect.anything());
    await new Promise((r) => setTimeout(r, 700));
    expect(saveProjectNotes).not.toHaveBeenCalled();

    saveProjectNotes.mockResolvedValue({ ok: true });
    fireEvent.change(screen.getByRole("textbox"), { target: { value: "mine\n\nfrom pi!" } });
    await waitFor(() => expect(saveProjectNotes).toHaveBeenCalledWith("demo", "mine\n\nfrom pi!"));
  });

  it("keeps what you are typing over a change that arrives meanwhile", async () => {
    const poll = deferred<{ text: string }>();
    fetchProjectNotes.mockReturnValue(poll.promise);
    saveProjectNotes.mockResolvedValue({ ok: true });
    render(<NotesPanel slug="demo" initial="mine" />);
    fireEvent.change(screen.getByRole("textbox"), { target: { value: "mine, more" } });
    poll.resolve({ text: "mine\n\nfrom pi" });
    await waitFor(() => expect(saveProjectNotes).toHaveBeenCalledWith("demo", "mine, more"));
    expect(screen.getByRole("textbox")).toHaveValue("mine, more");
  });
});
