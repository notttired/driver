import { useEffect, useState } from "react";

import { ApiTimeout, fetchModels, newThread } from "../../api/client.ts";
import { ESC_PRIORITY } from "../../hooks/useEscapeStack.ts";
import type { ModelsResponse, WebCard, WebProject } from "../../lib/types.ts";
import { Overlay, type Mutate } from "./Overlay.tsx";

export interface NewJobOverlayProps {
  open: boolean;
  onClose: () => void;
  /** the thread exists and its pi is open; the app opens its card */
  onCreated: (card: WebCard) => void;
  mutate: Mutate;
  onToast: (message: string) => void;
  /** the project in view: the thread is its */
  project: WebProject | undefined;
}

export function NewJobOverlay({ open, onClose, onCreated, mutate, onToast, project }: NewJobOverlayProps) {
  return (
    <Overlay id="new-job-overlay" open={open} priority={ESC_PRIORITY.job} onClose={onClose} panelClassName="new-panel">
      <NewThreadBody onClose={onClose} onCreated={onCreated} mutate={mutate} onToast={onToast} project={project} />
    </Overlay>
  );
}

/**
 * Name, model — then START: a blank thread is opened on the project in view,
 * in its folder. The dialog waits for pi's tmux session to come up so the
 * card's overlay that follows opens straight onto the pane. There is no
 * spec: the first message is typed to pi itself.
 */
function NewThreadBody({ onClose, onCreated, mutate, onToast, project }: Omit<NewJobOverlayProps, "open">) {
  const [name, setName] = useState("");
  const [model, setModel] = useState("");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [models, setModels] = useState<ModelsResponse | null>(null);

  useEffect(() => {
    let gone = false;
    fetchModels()
      .then((m) => {
        if (!gone) setModels(m);
      })
      .catch(() => {
        // the datalist is a convenience; typing a model id still works
      });
    return () => {
      gone = true;
    };
  }, []);

  const start = async () => {
    if (!project || busy) return;
    setBusy(true);
    setError("");
    let made: WebCard | undefined;
    const err = await mutate(async () => {
      made = (await newThread(project.slug, name.trim(), model.trim())).thread;
    });
    setBusy(false);
    if (err instanceof ApiTimeout) {
      onToast(`${name.trim() || "new thread"}: still starting — the board will catch up`);
      onClose();
    } else if (err) setError(err.message);
    else if (made) onCreated(made);
  };

  const onEnter = (e: React.KeyboardEvent<HTMLInputElement>) => {
    if (e.key === "Enter") {
      e.preventDefault();
      void start();
    }
  };
  const fallback = project?.model || models?.default;

  return (
    <>
      <div className="panel-head">
        <span className="panel-title">NEW THREAD</span>
        {project ? (
          <span className="as" title={project.dir}>
            in {project.name}
          </span>
        ) : null}
        <span className="spacer" />
        <button className="btn ghost" title="close (Esc)" onClick={onClose}>
          ✕
        </button>
      </div>
      <div className="editor-body">
        <div className="f-row">
          <label className="f-field grow">
            NAME
            <input
              id="editor-slug"
              placeholder="what this thread is about — left empty, thread N"
              autoFocus
              spellCheck={false}
              value={name}
              disabled={busy}
              onChange={(e) => {
                setName(e.target.value);
                setError("");
              }}
              onKeyDown={onEnter}
            />
          </label>
          <label className="f-field">
            MODEL
            <input
              id="new-model"
              list="new-model-options"
              autoComplete="off"
              spellCheck={false}
              placeholder={fallback ? `the project's · ${fallback}` : "default"}
              value={model}
              disabled={busy}
              onChange={(e) => setModel(e.target.value)}
              onKeyDown={onEnter}
            />
            <datalist id="new-model-options">
              {(models?.models ?? []).map((m) => (
                <option key={`${m.provider}/${m.id}`} value={`${m.provider}/${m.id}`} />
              ))}
            </datalist>
          </label>
        </div>
        <div className="editor-foot">
          <span className={"rename-hint" + (error ? " err" : "")} id="new-hint">
            {error ? (
              <>✗ {error}</>
            ) : busy ? (
              "opening pi…"
            ) : (
              <>→ START opens pi on a blank conversation in {project?.dir ?? "the project's folder"}; what you type first is its first prompt</>
            )}
          </span>
          <span className="spacer" />
          <button
            className="btn primary"
            id="new-start"
            disabled={!project || busy}
            title="open a thread on this project, with a pi of its own"
            onClick={() => void start()}
          >
            {busy ? <span className="submit-spinner" aria-hidden="true" /> : null}▶ START
          </button>
        </div>
      </div>
    </>
  );
}
