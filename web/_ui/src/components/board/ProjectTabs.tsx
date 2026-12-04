import { DndContext, MouseSensor, TouchSensor, closestCenter, useSensor, useSensors, type DragEndEvent } from "@dnd-kit/core";
import { SortableContext, arrayMove, rectSortingStrategy, useSortable } from "@dnd-kit/sortable";
import { useEffect, useMemo, useRef, useState, type CSSProperties, type KeyboardEvent as ReactKeyboardEvent, type ReactNode } from "react";

import { closeProject, createProject, editProject, orderProjects, reopenProject, type ProjectEdit } from "../../api/client.ts";
import { MOUSE_ACTIVATION, TOUCH_ACTIVATION } from "../../hooks/useDragReorder.ts";
import { jobColorVar } from "../../lib/format.ts";
import { projectToken } from "../../lib/status.ts";
import type { WebProject } from "../../lib/types.ts";
import { SwatchStrip } from "../overlays/SwatchStrip.tsx";

export interface ProjectTabsProps {
  /** the open projects, in their order (WebBoard.projects) */
  projects: WebProject[];
  /** the slug of the project in view */
  current: string;
  onSelect: (slug: string) => void;
  /** +: ask for a new project's name and folder */
  onNew: () => void;
  /** a project was made, edited, moved, closed or reopened: the board should
   *  refetch (awaited before a new project is selected, so its tab exists) */
  onChanged?: () => Promise<unknown> | void;
  onToast: (message: string) => void;
}

const message = (e: unknown) => (e instanceof Error ? e.message : String(e));

/** Close a project: its pis are closed and it leaves the row, to come back
 *  with ⌘⇧T. Asks first when one of its threads is working. Shared by the
 *  tab's ✕ and ⌘W on a bare board. */
export function closeProjectNow(p: WebProject, opts: { onChanged?: () => Promise<unknown> | void; onToast: (message: string) => void }): void {
  const working = p.counts.working;
  if (working > 0) {
    const who = working === 1 ? "1 of its threads is" : `${working} of its threads are`;
    if (!window.confirm(`Close ${p.name}? ${who} working: their pis are closed now, and go on when you reopen it (⌘⇧T).`)) return;
  }
  void closeProject(p.slug)
    .then(() => void opts.onChanged?.())
    .catch((e: unknown) => opts.onToast(`${p.name}: ${message(e)}`));
}

const tabSortId = (slug: string) => `project:${slug}`;

interface SortableTabProps {
  slug: string;
  children: (tab: { ref: (el: HTMLElement | null) => void; style: CSSProperties; handle: Record<string, (e: never) => void>; dragging: boolean }) => ReactNode;
}

function SortableTab({ slug, children }: SortableTabProps) {
  const { setNodeRef, listeners, transform, transition, isDragging } = useSortable({ id: tabSortId(slug) });
  const handle = useMemo(() => {
    const out: Record<string, (e: never) => void> = {};
    for (const [name, fn] of Object.entries(listeners ?? {})) {
      out[name] = (e: never) => {
        const target = (e as unknown as { target?: EventTarget | null }).target;
        if (target instanceof Element && target.closest(".project-close")) return;
        (fn as (ev: unknown) => void)(e);
      };
    }
    return out;
  }, [listeners]);
  return (
    <>
      {children({
        ref: setNodeRef,
        style: { transform: transform ? `translate3d(${Math.round(transform.x)}px, ${Math.round(transform.y)}px, 0)` : undefined, transition: transition ?? undefined },
        handle,
        dragging: isDragging,
      })}
    </>
  );
}

interface Editing {
  slug: string;
  name: string;
  label: string;
  model: string;
  color: string;
}

/**
 * The tabs under the top bar: one per open project, in the order you drag
 * them into — each with a dot for what its threads are doing, how many of
 * them need you, its label, and a ring while one of its cards rings. `+`
 * asks for a new project; ✕ closes one (⌘⇧T brings the one closed last
 * back), never the last; a double-click edits a tab's name, label, model
 * and colour.
 */
export function ProjectTabs({ projects, current, onSelect, onNew, onChanged, onToast }: ProjectTabsProps) {
  const [editing, setEditing] = useState<Editing | null>(null);
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);
  const [moved, setMoved] = useState<string[] | null>(null);
  const sensors = useSensors(
    useSensor(MouseSensor, { activationConstraint: MOUSE_ACTIVATION }),
    useSensor(TouchSensor, { activationConstraint: TOUCH_ACTIVATION }),
  );
  const shown = useMemo(() => {
    if (!moved) return projects;
    const placed = moved.map((slug) => projects.find((p) => p.slug === slug)).filter((p): p is WebProject => p !== undefined);
    return [...placed, ...projects.filter((p) => !moved.includes(p.slug))];
  }, [projects, moved]);
  const sortIds = useMemo(() => shown.map((p) => tabSortId(p.slug)), [shown]);
  const onDragEnd = (e: DragEndEvent) => {
    const from = sortIds.indexOf(String(e.active.id));
    const to = e.over ? sortIds.indexOf(String(e.over.id)) : -1;
    if (from < 0 || to < 0 || from === to) return;
    const next = arrayMove(shown, from, to).map((p) => p.slug);
    setMoved(next);
    void orderProjects(next)
      .then(() => onChanged?.())
      .catch((err: unknown) => onToast(`move project: ${message(err)}`))
      .finally(() => setMoved(null));
  };

  // ⌘⇧] / ⌘⇧[: the next / previous project, round the end. On the document,
  // so the pane (which leaves ⌘-combinations to the page) and the sidebar
  // both hear it; by key code, so the brackets are the brackets on any layout.
  useEffect(() => {
    if (projects.length < 2) return;
    const onKeyDown = (e: KeyboardEvent) => {
      if (!e.metaKey || !e.shiftKey || e.altKey || e.ctrlKey) return;
      const step = e.code === "BracketRight" ? 1 : e.code === "BracketLeft" ? -1 : 0;
      if (!step) return;
      e.preventDefault();
      const at = Math.max(0, projects.findIndex((p) => p.slug === current));
      onSelect(projects[(at + step + projects.length) % projects.length]!.slug);
    };
    document.addEventListener("keydown", onKeyDown);
    return () => document.removeEventListener("keydown", onKeyDown);
  }, [projects, current, onSelect]);

  // ⌘T: a project like the one in view, under the default name, no box to
  // fill; ⌘⇧T: the project closed last comes back, as a tab does in a browser
  const inFlight = useRef(false);
  const live = useRef({ current, onSelect, onChanged, onToast });
  live.current = { current, onSelect, onChanged, onToast };
  useEffect(() => {
    const onKeyDown = (e: KeyboardEvent) => {
      if (!e.metaKey || e.altKey || e.ctrlKey || e.key.toLowerCase() !== "t") return;
      e.preventDefault();
      if (inFlight.current) return;
      inFlight.current = true;
      const what = e.shiftKey ? "reopen project" : "new project";
      void (e.shiftKey ? reopenProject() : createProject({ like: live.current.current }))
        .then(async (res) => {
          await live.current.onChanged?.();
          live.current.onSelect(res.slug);
        })
        .catch((err: unknown) => live.current.onToast(`${what}: ${message(err)}`))
        .finally(() => {
          inFlight.current = false;
        });
    };
    document.addEventListener("keydown", onKeyDown);
    return () => document.removeEventListener("keydown", onKeyDown);
  }, []);

  const begin = (p: WebProject) => {
    setError("");
    setEditing({ slug: p.slug, name: p.name, label: p.label ?? "", model: p.model ?? "", color: p.color ?? "" });
  };
  const save = () => {
    if (!editing || busy) return;
    const was = projects.find((p) => p.slug === editing.slug);
    const edit: ProjectEdit = {};
    if (editing.name.trim() !== (was?.name ?? "")) edit.name = editing.name.trim();
    if (editing.label.trim() !== (was?.label ?? "")) edit.label = editing.label.trim();
    if (editing.model.trim() !== (was?.model ?? "")) edit.model = editing.model.trim();
    if (editing.color !== (was?.color ?? "")) edit.color = editing.color;
    if (Object.keys(edit).length === 0) {
      setEditing(null);
      return;
    }
    setBusy(true);
    setError("");
    void editProject(editing.slug, edit)
      .then(async (res) => {
        setEditing(null);
        await onChanged?.();
        if (res.slug !== editing.slug && editing.slug === current) onSelect(res.slug);
      })
      .catch((e: unknown) => setError(message(e)))
      .finally(() => setBusy(false));
  };
  const onEditKey = (e: ReactKeyboardEvent<HTMLInputElement>) => {
    if (e.key === "Enter") {
      e.preventDefault();
      save();
    } else if (e.key === "Escape") {
      e.preventDefault();
      e.stopPropagation();
      setEditing(null);
    }
  };
  const field = (key: "name" | "label" | "model", placeholder: string, autoFocus = false) => (
    <input
      className={`rename-input project-${key}-input`}
      aria-label={`project ${key}`}
      placeholder={placeholder}
      spellCheck={false}
      autoFocus={autoFocus}
      value={editing?.[key] ?? ""}
      disabled={busy}
      onChange={(e) => {
        setError("");
        setEditing((was) => (was ? { ...was, [key]: e.target.value } : was));
      }}
      onKeyDown={onEditKey}
    />
  );

  return (
    <div className="project-tabs" id="project-tabs" data-no-drag>
      <div className="project-row" role="tablist" aria-label="projects">
        <DndContext sensors={sensors} collisionDetection={closestCenter} onDragEnd={onDragEnd}>
          <SortableContext items={sortIds} strategy={rectSortingStrategy}>
            {shown.map((p) => {
              const tok = projectToken(p);
              const selected = p.slug === current;
              const needs = p.counts.blocked;
              const color = jobColorVar(p);
              return (
                <SortableTab key={p.slug} slug={p.slug}>
                  {(tab) => (
                    <button
                      ref={tab.ref}
                      style={{ ...tab.style, ...(color ? { "--job-color": color } : {}) } as CSSProperties}
                      {...tab.handle}
                      role="tab"
                      type="button"
                      className={"project-tab" + (selected ? " selected" : "") + (p.attention ? " attention" : "") + (tab.dragging ? " dragging" : "")}
                      aria-selected={selected}
                      data-project={p.slug}
                      title={`${p.name} — ${tok.text}${needs && tok.variant !== "needs-you" ? `, ${needs} need you` : ""}${p.attention ? ", a thread stopped since you last looked at it" : ""}\n${p.dir}${p.model ? `\nmodel ${p.model}` : ""}\ndouble-click to edit${projects.length > 1 ? " · drag to move · ✕ closes it (⌘⇧T brings it back)\n⌘⇧] / ⌘⇧[ next / previous project" : ""}`}
                      onClick={() => onSelect(p.slug)}
                      onDoubleClick={() => begin(p)}
                    >
                      <span className={`thread-dot status-${tok.variant}`} aria-hidden="true" />
                      <span className="project-name">{p.name}</span>
                      {needs ? <span className="project-count">{needs}</span> : null}
                      {p.label ? <span className="project-label">{p.label}</span> : null}
                      {p.has_notes ? (
                        <span className="notes-mark" aria-hidden="true">
                          ✎
                        </span>
                      ) : null}
                      {projects.length > 1 ? (
                        <span
                          className="project-close"
                          role="button"
                          aria-label={`close ${p.name}`}
                          onClick={(e) => {
                            e.stopPropagation();
                            closeProjectNow(p, { onChanged, onToast });
                          }}
                        >
                          ✕
                        </span>
                      ) : null}
                    </button>
                  )}
                </SortableTab>
              );
            })}
          </SortableContext>
        </DndContext>
        <button type="button" className="project-add" title="new project — a name and a folder (⌘T for one named by default)" onClick={onNew}>
          +
        </button>
      </div>
      {editing ? (
        <div className="rename-row project-edit-row">
          <div className="rename-line">
            {field("name", "name", true)}
            {field("label", "label")}
            {field("model", "model · default")}
            <SwatchStrip compact value={editing.color} disabled={busy} onPick={(color) => setEditing((was) => (was ? { ...was, color } : was))} />
            <button className="btn primary" disabled={busy} onClick={save}>
              {busy ? <span className="submit-spinner" aria-hidden="true" /> : null}save
            </button>
            <button className="btn ghost" disabled={busy} onClick={() => setEditing(null)}>
              cancel
            </button>
          </div>
          {error ? (
            <div className="rename-hint err">✗ {error}</div>
          ) : (
            <div className="rename-hint">→ the tab's name and the words beside it, the model its threads start on, and the colour its cards wear</div>
          )}
        </div>
      ) : null}
    </div>
  );
}
