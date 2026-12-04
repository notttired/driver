import { useCallback, useEffect, useRef, useState } from "react";

import { renameThread, type CardRef } from "../../api/client.ts";

export interface RenameControlState {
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
 * The rename flow's state. The box holds the thread's name; what is typed
 * becomes the name on its card, and the name its pi's session goes by.
 */
export function useRenameControl(
  card: CardRef | null,
  name: string,
  onRenamed: (() => void) | undefined,
  opts: { open?: boolean; beforeSubmit?: () => void | Promise<void> } = {},
): RenameControlState {
  const { open: overlayOpen = true, beforeSubmit } = opts;
  const thread = card?.thread ?? 0;
  const [open, setOpen] = useState(false);
  const [value, setValueRaw] = useState(name);
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);

  // a closed overlay must not carry a half-typed rename into the next card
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
    setValueRaw(name);
    setError("");
    setOpen(true);
  }, [name]);

  const cancel = useCallback(() => {
    setOpen(false);
    setError("");
  }, []);

  const setValue = useCallback((v: string) => {
    setValueRaw(v);
    setError("");
  }, []);

  const submit = useCallback(() => {
    const target = cardRef.current;
    if (!target || inFlight.current) return;
    const newName = value.trim();
    if (!newName) return;
    if (newName === name) {
      setOpen(false);
      return;
    }
    inFlight.current = true;
    setBusy(true);
    setError("");
    void (async () => {
      try {
        await beforeRef.current?.();
        await renameThread(target, newName);
        setOpen(false);
        onRenamed?.();
      } catch (e: unknown) {
        setError(e instanceof Error ? e.message : String(e));
      } finally {
        inFlight.current = false;
        setBusy(false);
      }
    })();
  }, [name, onRenamed, value]);

  return { open, value, error, busy, begin, cancel, setValue, submit };
}

export function RenameButton({ state, visible }: { state: RenameControlState; visible: boolean }) {
  return (
    <button
      className="btn ghost"
      id="job-rename"
      hidden={!visible || state.open}
      title="rename this thread — the name on its card"
      onClick={state.begin}
    >
      ✎ rename
    </button>
  );
}

export function RenameRow({ state }: { state: RenameControlState }) {
  if (!state.open) return null;
  return (
    <div className="rename-row" id="job-rename-row">
      <div className="rename-line">
        <input
          className="rename-input"
          placeholder="new name"
          spellCheck={false}
          autoFocus
          value={state.value}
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
        <button className="btn" disabled={!state.value.trim() || state.busy} onClick={state.submit}>
          rename
        </button>
        <button className="btn ghost" disabled={state.busy} onClick={state.cancel}>
          cancel
        </button>
      </div>
      {state.error ? (
        <div className="rename-hint err">✗ {state.error}</div>
      ) : (
        <div className="rename-hint">{state.value.trim() ? "→ the name on its card" : "→ a thread needs a name"}</div>
      )}
    </div>
  );
}
