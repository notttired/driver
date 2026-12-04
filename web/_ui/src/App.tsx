import { useCallback, useEffect, useMemo, useState } from "react";

import {
  addLane,
  deleteThread,
  fetchBrowserContext,
  forkThread,
  openProjectDir,
  pasteIntoThread,
  removeLane,
  renameLane,
  retryThread,
  unarchiveThread,
} from "./api/client.ts";
import { BoardView, type BoardActions } from "./components/board/BoardView.tsx";
import { DragProvider } from "./components/board/DragProvider.tsx";
import { GhostJobCard } from "./components/board/JobCard.tsx";
import { ProjectTabs, closeProjectNow } from "./components/board/ProjectTabs.tsx";
import { Chrome } from "./components/chrome/Chrome.tsx";
import { JobOverlay } from "./components/overlays/JobOverlay.tsx";
import { NewJobOverlay } from "./components/overlays/NewJobOverlay.tsx";
import { NewProjectOverlay } from "./components/overlays/NewProjectOverlay.tsx";
import { SettingsOverlay } from "./components/overlays/SettingsOverlay.tsx";
import { Toast, showToast } from "./components/overlays/Toast.tsx";
import { CommandPalette, type PalettePick } from "./components/palette/CommandPalette.tsx";
import { useBoard } from "./hooks/useBoard.ts";
import { readLS, writeLS } from "./hooks/useLocalStorage.ts";
import { ProjectCtx } from "./hooks/useProject.ts";
import { cardKey, threadOfKey } from "./lib/jobKey.ts";

const NO_CARDS: never[] = [];

const message = (e: unknown) => (e instanceof Error ? e.message : String(e));

export function App() {
  const board = useBoard();
  const { mutate, slug, setProject, byKey, byColumn, columns, refetch } = board;
  // the card open in front of you, per project: each project remembers the
  // card it was left on (this browser's memory, like the folded columns),
  // and shows it again when you come back to its tab
  const [open, setOpen] = useState<{ slug: string; key: string | null } | null>(null);
  const openKey = open !== null && open.slug === slug ? open.key : null;
  const loaded = board.fresh;
  useEffect(() => {
    if (!slug || !loaded || open?.slug === slug) return;
    const key = rememberedCard(slug);
    setOpen({ slug, key: key !== null && byKey.has(key) ? key : null });
  }, [slug, loaded, open, byKey]);
  const setOpenKey = useCallback(
    (key: string | null) => {
      if (!slug) return;
      setOpen({ slug, key });
      rememberCard(slug, key);
    },
    [slug],
  );
  const [newThread, setNewThread] = useState(false);
  const [newProject, setNewProject] = useState(false);
  const [palette, setPalette] = useState(false);
  const [settings, setSettings] = useState(false);

  const toastFailure = useCallback((what: string) => (err: Error | null) => {
    if (err) showToast(`${what}: ${err.message}`);
  }, []);

  const actions = useMemo<BoardActions>(
    () => ({
      onOpenJob: (key) => setOpenKey(key),
      // nothing on the board changes, so this bypasses mutate (no refetch)
      onOpenDir: () => {
        openProjectDir(slug).catch((e: unknown) => showToast(`${slug}: ${message(e)}`));
      },
      onRetry: async (targets) => {
        await Promise.all(targets.map((c) => mutate(() => retryThread({ slug, thread: c.id })).then(toastFailure(c.name))));
      },
      onNewJob: () => setNewThread(true),
      onUnarchive: (c) => void mutate(() => unarchiveThread({ slug, thread: c.id })).then(toastFailure(c.name)),
      onDeleteForever: (c) => void mutate(() => deleteThread({ slug, thread: c.id })).then(toastFailure(c.name)),
      onAddLane: (name) => void mutate(() => addLane(slug, name)).then(toastFailure(name)),
      onRenameLane: (id, name) => void mutate(() => renameLane(slug, id, name)).then(toastFailure(name)),
      onRemoveLane: (id) => void mutate(() => removeLane(slug, id)).then(toastFailure("remove column")),
    }),
    [mutate, slug, setOpenKey, toastFailure],
  );

  const closeOverlay = useCallback(() => setOpenKey(null), [setOpenKey]);
  const overlayOpen = openKey !== null || newThread || newProject || settings;
  const openPalette = useCallback(() => setPalette(true), []);
  const closePalette = useCallback(() => setPalette(false), []);

  // a card of another project: its project comes into view on that card
  const openCard = useCallback(
    (project: string, thread: number) => {
      const key = thread ? String(thread) : null;
      if (project === slug) {
        if (key !== null) setOpenKey(key);
        return;
      }
      if (key !== null) rememberCard(project, key);
      setProject(project);
    },
    [slug, setOpenKey, setProject],
  );
  // a pick lands on the pane, or on the project picked, over whatever was open
  const onPick = useCallback(
    (pick: PalettePick) => {
      setNewThread(false);
      setNewProject(false);
      openCard(pick.project || slug, pick.thread);
    },
    [openCard, slug],
  );

  const boardLoaded = board.board !== undefined;
  useEffect(() => {
    const onOpen = () => {
      const asked = window.driverPendingOpen;
      if (!asked || !boardLoaded) return;
      window.driverPendingOpen = undefined;
      setPalette(false);
      setSettings(false);
      setNewThread(false);
      setNewProject(false);
      openCard(asked.slug, asked.thread);
    };
    onOpen();
    window.addEventListener("driver:open", onOpen);
    return () => window.removeEventListener("driver:open", onOpen);
  }, [openCard, boardLoaded]);

  // ⌘⇧V: the browser's front tab, pasted into the open card's pane, nothing
  // sent — the question is yours to add
  const pasteContext = useCallback(() => {
    const card = openKey === null ? undefined : byKey.get(openKey);
    if (!card) return;
    fetchBrowserContext()
      .then((ctx) => pasteIntoThread({ slug, thread: card.id }, ctx.prompt).then(() => showToast(`pasted “${ctx.title}” into ${card.name}`)))
      .catch((e: unknown) => showToast(`paste context: ${message(e)} — see ⚙`));
  }, [openKey, byKey, slug]);

  // ⌘D: the open card forked as "thread N", no box to fill; the fork opens
  const forkOpen = useCallback(() => {
    const card = openKey === null ? undefined : byKey.get(openKey);
    if (!card) return;
    forkThread({ slug, thread: card.id }, "")
      .then(async (res) => {
        await refetch();
        setOpenKey(cardKey(res.thread));
        showToast(`forked as ${res.thread.name}`);
      })
      .catch((e: unknown) => showToast(`fork ${card.name}: ${message(e)}`));
  }, [openKey, byKey, slug, refetch, setOpenKey]);

  // ⌘] / ⌘[: the next / previous card in board order, round the end
  const stepCard = useCallback(
    (step: number) => {
      const order = columns.flatMap((col) => byColumn[col] ?? []).map(cardKey);
      if (!order.length) return;
      const at = openKey === null ? -1 : order.indexOf(openKey);
      const next = at < 0 ? (step > 0 ? 0 : order.length - 1) : (at + step + order.length) % order.length;
      setOpenKey(order[next]!);
    },
    [columns, byColumn, openKey, setOpenKey],
  );

  // ⌘K: the palette, from anywhere (ctrl-K too, unless a pane has it); ⌘N: a
  // new thread; ⌘D: fork the open card; ⌘] / ⌘[: the next / previous card;
  // ⌘W: close what is on top — the palette, a dialog, the open card, else
  // the project in view (Driver.app leaves the key to the page for this)
  const project = board.project;
  useEffect(() => {
    const onKeyDown = (e: KeyboardEvent) => {
      if (e.altKey) return;
      if (e.shiftKey) {
        if (e.metaKey && !e.ctrlKey && e.code === "KeyV") {
          e.preventDefault();
          pasteContext();
        }
        return;
      }
      const dialog = palette || settings || newThread || newProject;
      const step = e.code === "BracketRight" ? 1 : e.code === "BracketLeft" ? -1 : 0;
      if (step) {
        if (!e.metaKey || e.ctrlKey || dialog) return;
        e.preventDefault();
        stepCard(step);
        return;
      }
      const key = e.key.toLowerCase();
      if (key === "d") {
        if (!e.metaKey || e.ctrlKey || dialog || openKey === null) return;
        e.preventDefault();
        forkOpen();
        return;
      }
      if (key !== "n" && key !== "k" && key !== "w") return;
      if (!e.metaKey && !(e.ctrlKey && !overlayOpen)) return;
      e.preventDefault();
      if (key === "k") {
        setPalette(true);
        return;
      }
      if (key === "n") {
        setPalette(false);
        setNewProject(false);
        setNewThread(true);
        return;
      }
      if (palette) setPalette(false);
      else if (settings) setSettings(false);
      else if (newThread) setNewThread(false);
      else if (newProject) setNewProject(false);
      else if (openKey !== null) setOpenKey(null);
      else if (project) closeProjectNow(project, { onChanged: refetch, onToast: showToast });
    };
    document.addEventListener("keydown", onKeyDown);
    return () => document.removeEventListener("keydown", onKeyDown);
  }, [overlayOpen, setOpenKey, palette, settings, newThread, newProject, openKey, project, refetch, pasteContext, forkOpen, stepCard]);

  return (
    <ProjectCtx.Provider value={project}>
      <Chrome board={board.board} error={board.error} lastError={board.lastError} onSettings={() => setSettings(true)} />
      <ProjectTabs
        projects={board.projects}
        current={slug}
        onSelect={setProject}
        onNew={() => setNewProject(true)}
        onChanged={refetch}
        onToast={showToast}
      />
      <DragProvider board={board} onOpenJob={setOpenKey} onToast={showToast} renderOverlay={(card) => (card ? <GhostJobCard card={card} /> : null)}>
        <BoardView board={board} actions={actions} onSearch={openPalette} />
      </DragProvider>
      <JobOverlay openKey={openKey} board={board} mutate={mutate} onClose={closeOverlay} onOpen={setOpenKey} onToast={showToast} />
      <CommandPalette
        open={palette}
        cards={board.board?.threads ?? NO_CARDS}
        lanes={board.lanes}
        projects={board.projects}
        project={slug}
        onPick={onPick}
        onOpenDir={(target) => {
          openProjectDir(target).catch((e: unknown) => showToast(`${target}: ${message(e)}`));
        }}
        onClose={closePalette}
      />
      <NewJobOverlay
        open={newThread}
        onClose={() => setNewThread(false)}
        mutate={mutate}
        onToast={showToast}
        project={project}
        onCreated={(card) => {
          setNewThread(false);
          setOpenKey(cardKey(card));
        }}
      />
      <NewProjectOverlay
        open={newProject}
        onClose={() => setNewProject(false)}
        mutate={mutate}
        defaultDir={board.board?.default_dir ?? ""}
        like={slug}
        onCreated={(made) => {
          setNewProject(false);
          setProject(made);
        }}
      />
      <SettingsOverlay open={settings} onClose={() => setSettings(false)} onToast={showToast} />
      <Toast />
    </ProjectCtx.Provider>
  );
}

/** The card a project was last left on, in this browser. */
const CARD_KEY_PREFIX = "driver.card:";

function rememberedCard(slug: string): string | null {
  const id = threadOfKey(readLS(CARD_KEY_PREFIX + slug) ?? "");
  return id ? String(id) : null;
}

function rememberCard(slug: string, key: string | null): void {
  writeLS(CARD_KEY_PREFIX + slug, key);
}
