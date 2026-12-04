import { cleanup, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";

import type { WebCard } from "../../lib/types.ts";
import { makeCard } from "../../test/fixtures.ts";

const { forkThread } = vi.hoisted(() => ({
  forkThread: vi.fn<(card: { slug: string; thread: number }, name: string) => Promise<{ ok: true; thread: WebCard }>>(),
}));
vi.mock("../../api/client.ts", () => ({ forkThread }));

import { ForkButton, ForkRow, useForkControl, type ForkControlState } from "./ForkControl.tsx";

const CARD = { slug: "multi", thread: 7 };

function Harness({ onForked, before }: { onForked: (card: WebCard) => void; before?: () => Promise<void> }) {
  const state = useForkControl(CARD, onForked, { beforeSubmit: before });
  return (
    <>
      <ForkButton state={state} visible />
      <ForkRow state={state} />
    </>
  );
}

const stateStub = (over: Partial<ForkControlState>): ForkControlState => ({
  open: true,
  value: "",
  error: "",
  busy: false,
  begin: () => {},
  cancel: () => {},
  setValue: () => {},
  submit: () => {},
  ...over,
});

describe("ForkRow", () => {
  afterEach(cleanup);

  it("says what a fork is, and shows the server's refusal", () => {
    const { rerender } = render(<ForkRow state={stateStub({})} />);
    expect(screen.getByText(/a copy of this thread's conversation/)).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "⑂ fork" })).toBeEnabled();
    rerender(<ForkRow state={stateStub({ error: "dir is gone" })} />);
    expect(screen.getByText(/✗ dir is gone/)).toHaveClass("err");
    rerender(<ForkRow state={stateStub({ busy: true })} />);
    expect(screen.getByRole("button", { name: "⑂ fork" })).toBeDisabled();
    rerender(<ForkRow state={stateStub({ open: false })} />);
    expect(screen.queryByPlaceholderText(/name of the fork/)).toBeNull();
  });

  it("submits on Enter and cancels on Escape", () => {
    const submit = vi.fn();
    const cancel = vi.fn();
    render(<ForkRow state={stateStub({ submit, cancel })} />);
    const input = screen.getByPlaceholderText(/name of the fork/);
    fireEvent.keyDown(input, { key: "Enter" });
    fireEvent.keyDown(input, { key: "Escape" });
    expect(submit).toHaveBeenCalledTimes(1);
    expect(cancel).toHaveBeenCalledTimes(1);
  });
});

describe("useForkControl", () => {
  afterEach(() => {
    cleanup();
    forkThread.mockReset();
  });

  it("opens on an empty box, flushes, posts the thread and the name and reports the new card", async () => {
    const onForked = vi.fn();
    const before = vi.fn(() => Promise.resolve());
    const fork = makeCard({ id: 9, name: "Abacus v2", state: "blocked", from: 7 });
    forkThread.mockResolvedValue({ ok: true, thread: fork });
    render(<Harness onForked={onForked} before={before} />);
    expect(screen.queryByPlaceholderText(/name of the fork/)).toBeNull();
    fireEvent.click(screen.getByRole("button", { name: "⑂ fork" }));
    const input = screen.getByPlaceholderText(/name of the fork/) as HTMLInputElement;
    expect(input.value).toBe("");
    // the head button hides while the row is open
    expect(screen.getAllByRole("button", { name: "⑂ fork" })).toHaveLength(1);
    fireEvent.change(input, { target: { value: " Abacus  v2 " } });
    fireEvent.keyDown(input, { key: "Enter" });
    await waitFor(() => expect(onForked).toHaveBeenCalledWith(fork));
    expect(before).toHaveBeenCalledTimes(1);
    expect(forkThread).toHaveBeenCalledWith(CARD, "Abacus  v2");
    expect(screen.queryByPlaceholderText(/name of the fork/)).toBeNull();
  });

  it("forks under the daemon's own name when the box is left empty", async () => {
    const onForked = vi.fn();
    forkThread.mockResolvedValue({ ok: true, thread: makeCard({ id: 9, name: "thread 4" }) });
    render(<Harness onForked={onForked} />);
    fireEvent.click(screen.getByRole("button", { name: "⑂ fork" }));
    fireEvent.keyDown(screen.getByPlaceholderText(/name of the fork/), { key: "Enter" });
    await waitFor(() => expect(forkThread).toHaveBeenCalledWith(CARD, ""));
  });

  it("keeps the row open with the server's reason when the fork is refused", async () => {
    const onForked = vi.fn();
    forkThread.mockRejectedValue(new Error("project multi is closed — reopen it first"));
    render(<Harness onForked={onForked} />);
    fireEvent.click(screen.getByRole("button", { name: "⑂ fork" }));
    fireEvent.keyDown(screen.getByPlaceholderText(/name of the fork/), { key: "Enter" });
    expect(await screen.findByText(/is closed/)).toHaveClass("err");
    expect(onForked).not.toHaveBeenCalled();
    expect(screen.getByPlaceholderText(/name of the fork/)).toBeInTheDocument();
  });
});
