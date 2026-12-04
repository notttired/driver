import { useCallback, useEffect, useRef, useState } from "react";

import { forkThread, type CardRef } from "../../api/client.ts";
import type { WebCard } from "../../lib/types.ts";

export interface ForkControlState {
  open: boolean;
  value: string;
  error: string;
  busy: boolean;
  begin: () => void;
  cancel: () => void;
  setValue: (v: string) => void;
  submit: () => void;
}

/**
 * The fork flow's state, the rename control's twin: the box takes a name for
 * the copy (left empty, the daemon numbers it "thread N"). Lives ABOVE the
 * keyed overlay body like the rename control — a successful fork re-points
 * the overlay at the copy, which remounts the body.
 */
export function useForkControl(
  card: CardRef | null,
  onForked: ((card: WebCard) => void) | undefined,
  opts: { open?: boolean; beforeSubmit?: () => void | Promise<void> } = {},
): ForkControlState {
  const { open: overlayOpen = true, beforeSubmit } = opts;
  const thread = card?.thread ?? 0;
  const [open, setOpen] = useState(false);
  const [value, setValueRaw] = useState("");
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);

  // a closed overlay, or another card, must not carry a half-typed fork along
  useEffect(() => {
    if (overlayOpen) return;
    setOpen(false);
    setError("");
  }, [overlayOpen]);
  useEffect(() => {
    setOpen(false);
    setError("");
  }, [thread]);

  const beforeRef = useRef(beforeSubmit);
  beforeRef.current = beforeSubmit;
  const cardRef = useRef(card);
  cardRef.current = card;
  const inFlight = useRef(false);

  const begin = useCallback(() => {
    setValueRaw("");
    setError("");
    setOpen(true);
  }, []);

  const cancel = useCallback(() => {
    setOpen(false);
    setError("");
  }, []);

  const setValue = useCallback((v: string) => {
    setValueRaw(v);
    setError("");
  }, []);

  const submit = useCallback(() => {
    const from = cardRef.current;
    if (!from || inFlight.current) return;
    inFlight.current = true;
    setBusy(true);
    setError("");
    void (async () => {
      try {
        await beforeRef.current?.();
        const res = await forkThread(from, value.trim());
        setOpen(false);
        onForked?.(res.thread);
      } catch (e: unknown) {
        setError(e instanceof Error ? e.message : String(e));
      } finally {
        inFlight.current = false;
        setBusy(false);
      }
    })();
  }, [onForked, value]);

  return { open, value, error, busy, begin, cancel, setValue, submit };
}

export function ForkButton({ state, visible }: { state: ForkControlState; visible: boolean }) {
  return (
    <button
      className="btn ghost"
      id="job-fork"
      hidden={!visible || state.open}
      title="fork this thread — a new card after it, with a copy of its conversation and a pi of its own (⌘D forks without asking for a name)"
      onClick={state.begin}
    >
      ⑂ fork
    </button>
  );
}

export function ForkRow({ state }: { state: ForkControlState }) {
  if (!state.open) return null;
  return (
    <div className="rename-row fork-row" id="job-fork-row">
      <div className="rename-line">
        <input
          className="rename-input"
          placeholder="name of the fork — left empty, thread N"
          spellCheck={false}
          autoFocus
          value={state.value}
          disabled={state.busy}
          onChange={(e) => state.setValue(e.target.value)}
          onKeyDown={(e) => {
            if (e.key === "Enter") {
              e.preventDefault();
              state.submit();
            } else if (e.key === "Escape") {
              e.preventDefault();
              e.stopPropagation();
              state.cancel();
            }
          }}
        />
        <button className="btn primary" disabled={state.busy} onClick={state.submit}>
          {state.busy ? <span className="submit-spinner" aria-hidden="true" /> : null}⑂ fork
        </button>
        <button className="btn ghost" disabled={state.busy} onClick={state.cancel}>
          cancel
        </button>
      </div>
      {state.error ? (
        <div className="rename-hint err">✗ {state.error}</div>
      ) : (
        <div className="rename-hint">
          {state.busy ? "copying…" : "→ a new card after this one: a copy of this thread's conversation up to its finished work, with a pi of its own"}
        </div>
      )}
    </div>
  );
}
