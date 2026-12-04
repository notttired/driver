import { Suspense, lazy, useCallback, useEffect, useMemo, useRef, useState } from "react";

import {
  ApiTimeout,
  archiveThread,
  deleteThread,
  doneThread,
  fetchModels,
  fetchProjectNotes,
  killThread,
  openProjectDir,
  reactivateThread,
  retryThread,
  reviewThread,
  seenThread,
  setCardColor,
  startThread,
  stopThread,
  unarchiveThread,
  watchThread,
  type CardRef,
} from "../../api/client.ts";
import type { BoardModel } from "../../hooks/useBoard.ts";
import { ESC_PRIORITY } from "../../hooks/useEscapeStack.ts";
import { cardKey, threadOfKey } from "../../lib/jobKey.ts";
import { statusToken } from "../../lib/status.ts";
import type { ModelsResponse, WebCard, WebProject } from "../../lib/types.ts";
import { readLS, writeLS } from "../../hooks/useLocalStorage.ts";
import { DEFAULT_SPLIT, MAX_SPLIT, MIN_SPLIT, SPLIT_KEY, clampSplit, splitFromPointer } from "../../lib/split.ts";
import { ConversationPanel } from "./ConversationPanel.tsx";
import { ForkButton, ForkRow, useForkControl, type ForkControlState } from "./ForkControl.tsx";
import { LaunchForm } from "./LaunchForm.tsx";
import { WorkChips, workOf } from "../board/chips/WorkChips.tsx";
import { NotesPanel } from "./NotesPanel.tsx";
import { Overlay, type Mutate } from "./Overlay.tsx";
import { RenameButton, RenameRow, useRenameControl, type RenameControlState } from "./RenameControl.tsx";
import { SideSwitch, type SideView } from "./SideSwitch.tsx";
import { SwatchStrip } from "./SwatchStrip.tsx";

// xterm is half the bundle; it loads the first time an opened thread's pane shows
const TerminalPane = lazy(() =>
  import("./TerminalPane.tsx").then((m) => ({ default: m.TerminalPane })),
);

type Flush = () => Promise<void>;
type RegisterFlush = (fn: Flush | null) => void;

export interface JobOverlayProps {
  /** board key (cardKey()) of the open card, null when closed */
  openKey: string | null;
  board: BoardModel;
  mutate: Mutate;
  onClose: () => void;
  /** a fork landed; the app opens its card */
  onOpen: (key: string) => void;
  onToast: (message: string) => void;
}

/**
 * A card's detail view: one thread. Head: name (+ rename, fork), colour,
 * status, its issue and open PRs, the project's folder, actions by state.
 * Body: pi's pane once the thread is opened (a draft whose pi is up,
 * working, blocked, done), the launch form (model, START) for one that is
 * not started; sidebar: the conversation record and the project's notes
 * side by side. The body is keyed by thread — another card is a fresh mount
 * — while the rename and fork controls and the auto-close rule live up here
 * where they survive that remount.
 */
export function JobOverlay({ openKey, board, mutate, onClose, onOpen, onToast }: JobOverlayProps) {
  const open = openKey !== null;
  const card = openKey === null ? undefined : board.byKey.get(openKey);
  const slug = board.slug;
  const thread = openKey === null ? 0 : threadOfKey(openKey);
  const ref = useMemo<CardRef | null>(() => (thread ? { slug, thread } : null), [slug, thread]);

  // auto-close when the card leaves the board (delete, or its project is
  // closed from elsewhere) — captured lazily, since a just-made thread may
  // not be on the board yet; state changes are not departures
  const seen = useRef(false);
  useEffect(() => {
    seen.current = false;
  }, [openKey]);
  useEffect(() => {
    if (openKey === null) return;
    if (board.byKey.has(openKey)) seen.current = true;
    else if (seen.current) onClose();
  }, [board.byKey, openKey, onClose]);

  // pending autosaves (form, notes) are flushed before a rename or a start
  const flushers = useRef(new Map<string, Flush>());
  const registerFlush = useCallback(
    (name: string): RegisterFlush =>
      (fn) => {
        if (fn) flushers.current.set(name, fn);
        else flushers.current.delete(name);
      },
    [],
  );
  const registerFormFlush = useMemo(() => registerFlush("form"), [registerFlush]);
  const registerNotesFlush = useMemo(() => registerFlush("notes"), [registerFlush]);
  const flushAll = useCallback(async () => {
    await Promise.all([...flushers.current.values()].map((f) => f()));
  }, []);

  const refetch = board.refetch;
  const rename = useRenameControl(ref, card?.name ?? "", () => void refetch(), { open, beforeSubmit: flushAll });
  const fork = useForkControl(
    ref,
    (made) => {
      void refetch();
      onOpen(cardKey(made));
      onToast(`forked as ${made.name}`);
    },
    { open, beforeSubmit: flushAll },
  );

  return (
    <Overlay id="job-overlay" open={open} priority={ESC_PRIORITY.job} onClose={onClose} panelClassName="job-panel">
      {ref !== null ? (
        <JobPanel
          key={ref.thread}
          card={ref}
          job={card}
          project={board.project}
          board={board}
          mutate={mutate}
          onClose={onClose}
          onToast={onToast}
          rename={rename}
          fork={fork}
          registerFormFlush={registerFormFlush}
          registerNotesFlush={registerNotesFlush}
          flushAll={flushAll}
        />
      ) : null}
    </Overlay>
  );
}

interface JobPanelProps {
  card: CardRef;
  job: WebCard | undefined;
  project: WebProject | undefined;
  board: BoardModel;
  mutate: Mutate;
  onClose: () => void;
  onToast: (message: string) => void;
  rename: RenameControlState;
  fork: ForkControlState;
  registerFormFlush: RegisterFlush;
  registerNotesFlush: RegisterFlush;
  flushAll: Flush;
}

function JobPanel({
  card,
  job,
  project,
  board,
  mutate,
  onClose,
  onToast,
  rename,
  fork,
  registerFormFlush,
  registerNotesFlush,
  flushAll,
}: JobPanelProps) {
  const { slug } = card;
  const [notes, setNotes] = useState<string | null>(null);
  const [notesError, setNotesError] = useState("");
  const [epoch, setEpoch] = useState(0);
  const [models, setModels] = useState<ModelsResponse | null>(null);
  const [busy, setBusy] = useState<string | null>(null);

  // the notes are the project's: read once before the panel mounts, so what
  // is typed first never overwrites what is there
  useEffect(() => {
    const ac = new AbortController();
    fetchProjectNotes(slug, ac.signal)
      .then((n) => {
        setNotes(n.text);
        setNotesError("");
      })
      .catch((e: unknown) => {
        if (!ac.signal.aborted) setNotesError(e instanceof Error ? e.message : String(e));
      });
    return () => ac.abort();
  }, [slug, epoch]);

  const opened = job?.opened ?? true;
  const archived = job?.archived ?? false;
  const title = job?.name ?? `thread ${card.thread}`;

  // the attention ring waits for exactly this: the card open in front of the
  // operator. One acknowledgement per ring — the board refetch after the
  // write drops the flag; should it come back while the card is still in
  // view (pi went quiet again), they are looking at it, so it goes again.
  const due = job?.attention ?? false;
  const acknowledged = useRef(false);
  useEffect(() => {
    if (!due) {
      acknowledged.current = false;
      return;
    }
    if (acknowledged.current) return;
    acknowledged.current = true;
    void mutate(() => seenThread(card));
  }, [due, card, mutate]);

  // the model datalist is only needed by the launch form
  useEffect(() => {
    if (opened || models) return;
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
  }, [opened, models]);

  const run = async (name: string, op: () => Promise<unknown>, opts: { flush?: boolean } = {}) => {
    if (busy) return;
    setBusy(name);
    try {
      if (opts.flush) await flushAll();
      const err = await mutate(op);
      if (err instanceof ApiTimeout) onToast(`${title}: still starting — the board will catch up`);
      else if (err) onToast(`${title}: ${err.message}`);
    } finally {
      setBusy(null);
    }
  };

  const tok = statusToken(job ?? { state: "draft" });
  const dir = project?.dir ?? "";
  // the sidebar: the conversation, or the notes when asked
  const [side, setSide] = useState<SideView>("conversation");
  const sideHead = <SideSwitch view={side} onSwitch={setSide} />;
  const live = job?.live ?? false;
  // attach whenever a tmux session can exist: opened drafts, working and
  // blocked threads keep theirs even after pi exits (dead pane, last screen
  // intact); done threads had theirs killed, so the pane shows the ended
  // banner straight away.
  const attach = opened && job?.state !== "done" && !archived;
  // main/sidebar split, the main pane's share in percent; dragged on the
  // divider, remembered per browser.
  const [split, setSplit] = useState(() => clampSplit(Number(readLS(SPLIT_KEY) ?? DEFAULT_SPLIT)));
  const bodyRef = useRef<HTMLDivElement | null>(null);
  useEffect(() => {
    writeLS(SPLIT_KEY, String(split));
  }, [split]);
  const dragSplit = (e: React.PointerEvent<HTMLDivElement>) => {
    if (!e.currentTarget.hasPointerCapture(e.pointerId)) return;
    const r = bodyRef.current?.getBoundingClientRect();
    if (r) setSplit(splitFromPointer(e.clientX, r.left, r.width));
  };
  const effState = archived ? "archived" : (job?.state ?? "draft");

  const actions = (() => {
    const b = (name: string, label: string, op: () => Promise<unknown>, extra: { cls?: string; disabled?: boolean; title?: string; confirm?: string; flush?: boolean } = {}) => (
      <button
        key={name}
        className={extra.cls ?? "btn"}
        data-action={name}
        disabled={busy !== null || extra.disabled === true}
        title={extra.title}
        onClick={() => {
          if (extra.confirm && !window.confirm(extra.confirm)) return;
          void run(name, op, { flush: extra.flush });
        }}
      >
        {busy === name ? <span className="submit-spinner" aria-hidden="true" /> : null}
        {label}
      </button>
    );
    switch (effState) {
      case "draft":
        // two kinds of draft: not started (launch form, START) and opened
        // (pi at its prompt, nothing sent — the pane, DONE and CANCEL)
        return opened
          ? [
              b("done", "✓ DONE", () => doneThread(card), { title: "close pi, mark done" }),
              b("cancel", "✕ CANCEL", () => killThread(card), {
                cls: "btn ghost danger",
                title: "close pi; the thread goes back to not started",
                confirm: `Cancel ${title}? Its pi is closed and the thread goes back to not started.`,
              }),
            ]
          : [
              b("start", "▶ START", () => startThread(card), {
                cls: "btn primary",
                title: "open pi in the project's folder (drag to WORKING does the same)",
                flush: true,
              }),
            ];
      case "working":
      case "blocked":
        return [
          ...(job?.retryable
            ? [
                b("retry", "↻ RETRY", () => retryThread(card), {
                  cls: "btn primary",
                  title:
                    job.pi?.state === "exited"
                      ? "start pi again on this conversation; it continues if it was cut off mid-turn"
                      : "pi gave up on its last turn: tell it to continue",
                }),
              ]
            : []),
          b("stop", "■ STOP", () => stopThread(card), {
            disabled: !live,
            title: "send Escape to the pane — interrupt what its pi is doing",
          }),
          b("review", "🔍 REVIEW", () => reviewThread(card), {
            disabled: !live,
            title: "ask this thread's pi for an adversarial review of its work from a second agent (ae-deep-reviewer); it reports the findings and changes nothing until you say",
          }),
          b("watch", "👁 WATCH", () => watchThread(card), {
            disabled: !live,
            title: "ask this thread's pi to get the work merged, fixing failing checks, review comments and conflicts itself and asking you only about critical design decisions; then to follow the deploy and watch it for 30 minutes",
          }),
          b("done", "✓ DONE", () => doneThread(card), { title: "kill the session, mark done" }),
          b("cancel", "✕ CANCEL", () => killThread(card), {
            cls: "btn ghost danger",
            title: "kill the session and return the thread to DRAFT",
            confirm: `Cancel ${title}? Its session is killed and it returns to DRAFT.`,
          }),
        ];
      case "done":
        return [
          b("reactivate", "↻ REACTIVATE", () => reactivateThread(card), {
            cls: "btn primary",
            title: "relaunch pi on the same conversation",
          }),
          b("archive", "▣ ARCHIVE", () => archiveThread(card), {
            disabled: live,
            title: live ? "a live session cannot be archived" : "archive",
          }),
        ];
      case "archived":
        return [
          b("unarchive", "⬆ UNARCHIVE", () => unarchiveThread(card)),
          b("delete", "✕ DELETE FOREVER", () => deleteThread(card), {
            cls: "btn ghost danger",
            confirm: `Delete ${title} forever? This removes its conversation.`,
          }),
        ];
      default:
        return [];
    }
  })();

  return (
    <>
      <div className="panel-head">
        <span className="panel-title" title={`thread ${card.thread}`}>
          {title}
        </span>
        {project ? (
          <span className="as" title="its project — the folder it works in, the notes and the model it starts on are the project's">
            in {project.name}
          </span>
        ) : null}
        <RenameButton state={rename} visible={!archived} />
        <ForkButton state={fork} visible />
        <SwatchStrip
          compact
          value={job?.color}
          disabled={archived || busy !== null}
          onPick={(c) => void run("color", () => setCardColor(card, c))}
        />
        <span className={`status status-${tok.variant}` + (live ? " live" : "")} title={tok.title ?? tok.detail}>
          {archived ? "■ archived" : tok.text}
          {tok.detail ? <i className="tool">{tok.detail}</i> : null}
        </span>
        <WorkChips work={workOf(job)} />
        {dir ? (
          <span
            className="dir"
            title={`${dir}\n⌘-click: open in editor`}
            onClick={(e) => {
              if (!e.metaKey) return;
              openProjectDir(slug).catch((err: unknown) => onToast(`${slug}: ${err instanceof Error ? err.message : String(err)}`));
            }}
          >
            {dir}
          </span>
        ) : null}
        <span className="spacer" />
        {actions}
        <button className="btn ghost" id="job-close" title="close (Esc)" onClick={onClose}>
          ✕
        </button>
      </div>
      <RenameRow state={rename} />
      <ForkRow state={fork} />
      <div className="job-body" ref={bodyRef} style={{ "--job-split": String(split) } as React.CSSProperties}>
        <div className="job-main">
          {!opened ? (
            <LaunchForm
              card={card}
              model={job?.model ?? ""}
              projectModel={project?.model ?? ""}
              models={models}
              registerFlush={registerFormFlush}
            />
          ) : (
            <Suspense fallback={<div className="editor-hint">loading terminal…</div>}>
              <TerminalPane key={`${slug}:${card.thread}`} slug={slug} thread={card.thread} attach={attach} />
            </Suspense>
          )}
        </div>
        <div
          className="job-divider"
          role="separator"
          aria-orientation="vertical"
          aria-label="resize panes"
          aria-valuenow={split}
          aria-valuemin={MIN_SPLIT}
          aria-valuemax={MAX_SPLIT}
          tabIndex={0}
          title="drag to resize · double-click for half and half"
          onPointerDown={(e) => {
            e.preventDefault();
            e.currentTarget.setPointerCapture(e.pointerId);
            document.body.classList.add("splitting");
          }}
          onPointerMove={dragSplit}
          onPointerUp={(e) => {
            e.currentTarget.releasePointerCapture(e.pointerId);
            document.body.classList.remove("splitting");
          }}
          onPointerCancel={() => document.body.classList.remove("splitting")}
          onDoubleClick={() => setSplit(DEFAULT_SPLIT)}
          onKeyDown={(e) => {
            if (e.key === "ArrowLeft") setSplit((v) => clampSplit(v - 5));
            else if (e.key === "ArrowRight") setSplit((v) => clampSplit(v + 5));
            else if (e.key === "Home") setSplit(DEFAULT_SPLIT);
          }}
        />
        <aside className="job-side">
          <div className="side-main">
            <ConversationPanel
              key={`${slug}:${card.thread}`}
              slug={slug}
              thread={card.thread}
              opened={opened}
              pi={job?.pi}
              head={sideHead}
              hidden={side !== "conversation"}
            />
            {notes !== null ? (
              <NotesPanel
                slug={slug}
                initial={notes}
                head={sideHead}
                hidden={side !== "notes"}
                onSaved={() => void board.refetch()}
                registerFlush={registerNotesFlush}
              />
            ) : side === "notes" ? (
              <section className="side-panel notes-panel">
                <div className="side-head">{sideHead}</div>
                {notesError ? (
                  <div className="answer-note">
                    ✗ {notesError}{" "}
                    <button className="btn" onClick={() => setEpoch((e) => e + 1)}>
                      retry
                    </button>
                  </div>
                ) : (
                  <div className="editor-hint">loading…</div>
                )}
              </section>
            ) : null}
          </div>
        </aside>
      </div>
    </>
  );
}
