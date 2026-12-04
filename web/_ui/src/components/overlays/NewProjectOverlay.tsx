import { useEffect, useState } from "react";

import { createProject, fetchDirs, fetchModels } from "../../api/client.ts";
import { useDebouncedCallback } from "../../hooks/useDebouncedDraft.ts";
import { ESC_PRIORITY } from "../../hooks/useEscapeStack.ts";
import type { ModelsResponse } from "../../lib/types.ts";
import { Overlay, type Mutate } from "./Overlay.tsx";

const DIRS_DEBOUNCE_MS = 200;

export interface NewProjectOverlayProps {
  open: boolean;
  onClose: () => void;
  onCreated: (slug: string) => void;
  mutate: Mutate;
  defaultDir: string;
  like: string;
}

export function NewProjectOverlay({ open, onClose, onCreated, mutate, defaultDir, like }: NewProjectOverlayProps) {
  return (
    <Overlay id="new-project-overlay" open={open} priority={ESC_PRIORITY.job} onClose={onClose} panelClassName="new-panel">
      <NewProjectBody onClose={onClose} onCreated={onCreated} mutate={mutate} defaultDir={defaultDir} like={like} />
    </Overlay>
  );
}

function NewProjectBody({ onClose, onCreated, mutate, defaultDir, like }: Omit<NewProjectOverlayProps, "open">) {
  const [name, setName] = useState("");
  const [dir, setDir] = useState(defaultDir);
  const [model, setModel] = useState("");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [dirs, setDirs] = useState<string[]>([]);
  const [models, setModels] = useState<ModelsResponse | null>(null);

  useEffect(() => {
    let gone = false;
    fetchModels()
      .then((m) => {
        if (!gone) setModels(m);
      })
      .catch(() => {});
    return () => {
      gone = true;
    };
  }, []);

  const dirLookup = useDebouncedCallback((q: string) => {
    fetchDirs(q)
      .then((r) => setDirs(r.dirs))
      .catch(() => setDirs([]));
  }, DIRS_DEBOUNCE_MS);
  useEffect(() => {
    dirLookup.call(dir);
  }, [dir, dirLookup]);

  const create = async () => {
    if (busy) return;
    setBusy(true);
    setError("");
    let slug = "";
    const err = await mutate(async () => {
      slug = (await createProject({ name: name.trim(), dir, model: model.trim(), like })).slug;
    });
    setBusy(false);
    if (err) setError(err.message);
    else onCreated(slug);
  };

  const onEnter = (e: React.KeyboardEvent<HTMLInputElement>) => {
    if (e.key === "Enter") {
      e.preventDefault();
      void create();
    }
  };

  return (
    <>
      <div className="panel-head">
        <span className="panel-title">NEW PROJECT</span>
        <span className="spacer" />
        <button className="btn ghost" title="close (Esc)" onClick={onClose}>
          ✕
        </button>
      </div>
      <div className="editor-body">
        <label className="f-field grow">
          NAME
          <input
            id="project-name"
            placeholder="what this project is — left empty, project N"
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
        <div className="f-row">
          <label className="f-field grow">
            FOLDER
            <input
              id="new-dir"
              list="new-dir-options"
              autoComplete="off"
              spellCheck={false}
              placeholder="~/src/…"
              value={dir}
              disabled={busy}
              onChange={(e) => {
                setDir(e.target.value);
                setError("");
              }}
              onKeyDown={onEnter}
            />
            <datalist id="new-dir-options">
              {dirs.map((d) => (
                <option key={d} value={d} />
              ))}
            </datalist>
          </label>
          <label className="f-field">
            MODEL
            <input
              id="new-model"
              list="new-model-options"
              autoComplete="off"
              spellCheck={false}
              placeholder={models?.default ? `default · ${models.default}` : "default"}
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
          <span className={"rename-hint" + (error ? " err" : "")} id="new-project-hint">
            {error ? <>✗ {error}</> : "→ a tab of its own, with the columns of the project in view and no threads; every thread works in the folder"}
          </span>
          <span className="spacer" />
          <button className="btn primary" id="new-project-create" disabled={busy} onClick={() => void create()}>
            {busy ? <span className="submit-spinner" aria-hidden="true" /> : null}+ CREATE
          </button>
        </div>
      </div>
    </>
  );
}
