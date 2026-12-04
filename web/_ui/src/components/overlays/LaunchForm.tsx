import { useEffect, useRef, useState } from "react";

import { setThreadModel, type CardRef } from "../../api/client.ts";
import { useDebouncedCallback } from "../../hooks/useDebouncedDraft.ts";
import type { ModelsResponse } from "../../lib/types.ts";

export const FORM_AUTOSAVE_MS = 600;

export interface LaunchFormProps {
  card: CardRef;
  /** the thread's own model; "" = the project's */
  model: string;
  /** the project's model, for the placeholder */
  projectModel: string;
  models: ModelsResponse | null;
  /** lets the overlay flush a pending save before a start */
  registerFlush?: (fn: (() => Promise<void>) | null) => void;
}

type SaveState =
  | { kind: "idle" }
  | { kind: "dirty" }
  | { kind: "saving" }
  | { kind: "saved" }
  | { kind: "error"; message: string };

/**
 * A not-started thread's settings: the model (datalist from /api/models) —
 * what START hands to pi. Every change autosaves 600ms later. There is no
 * spec: the thread is briefed in its pane once pi is open.
 */
export function LaunchForm({ card, model: initial, projectModel, models, registerFlush }: LaunchFormProps) {
  const [model, setModel] = useState(initial);
  const [save, setSave] = useState<SaveState>({ kind: "idle" });
  const inflight = useRef<Promise<void> | null>(null);
  const seeded = useRef(false);

  const doSave = (m: string) => {
    setSave({ kind: "saving" });
    const p = setThreadModel(card, m)
      .then(() => setSave({ kind: "saved" }))
      .catch((e: unknown) => setSave({ kind: "error", message: e instanceof Error ? e.message : String(e) }))
      .finally(() => {
        if (inflight.current === p) inflight.current = null;
      });
    inflight.current = p;
  };
  const debounced = useDebouncedCallback(doSave, FORM_AUTOSAVE_MS);

  useEffect(() => {
    if (!seeded.current) {
      seeded.current = true;
      return;
    }
    setSave({ kind: "dirty" });
    debounced.call(model);
  }, [model, debounced]);

  useEffect(() => {
    if (!registerFlush) return;
    registerFlush(async () => {
      debounced.flush();
      await inflight.current;
    });
    return () => registerFlush(null);
  }, [registerFlush, debounced]);

  const fallback = projectModel || models?.default;

  return (
    <form className="editor-form launch-form" onSubmit={(e) => e.preventDefault()} data-no-drag>
      <div className="f-row">
        <label className="f-field grow">
          MODEL
          <input
            id="editor-model"
            list="model-options"
            autoComplete="off"
            spellCheck={false}
            placeholder={fallback ? `the project's · ${fallback}` : "default"}
            value={model}
            onChange={(e) => setModel(e.target.value)}
          />
          <datalist id="model-options">
            {(models?.models ?? []).map((m) => (
              <option key={`${m.provider}/${m.id}`} value={`${m.provider}/${m.id}`} />
            ))}
          </datalist>
        </label>
      </div>
      <div className="editor-foot">
        <span className={"editor-hint" + (save.kind === "error" ? " err" : "")} id="editor-hint">
          {save.kind === "idle"
            ? "autosaves · START (or a drag to WORKING) opens pi"
            : save.kind === "dirty"
              ? "…"
              : save.kind === "saving"
                ? "saving…"
                : save.kind === "saved"
                  ? "saved"
                  : `✗ ${save.message}`}
        </span>
      </div>
      <p className="launch-note">
        Not started. START opens a tmux session running pi in the project&apos;s folder, on a fresh conversation, and
        shows its pane here; whatever you type first is pi&apos;s first prompt. The thread stays in DRAFT until pi
        starts on that message.
      </p>
    </form>
  );
}
