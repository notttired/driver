import { useCallback, useEffect, useMemo, useRef, useState } from "react";

import { fetchBoard } from "../api/client.ts";
import { COLUMNS, columnOrder, type Column } from "../lib/columns.ts";
import { bucketCards } from "../lib/format.ts";
import { cardKey } from "../lib/jobKey.ts";
import type { WebBoard, WebCard, WebLane, WebProject } from "../lib/types.ts";
import { readLS, writeLS } from "./useLocalStorage.ts";
import { usePoll } from "./usePoll.ts";

export const BOARD_POLL_MS = 3000;

export const PROJECT_KEY = "driver.project";

export interface BoardModel {
  board: WebBoard | undefined;
  /** the poll's latest failure — the chrome's "unreachable" signal */
  error: Error | undefined;
  /** the open projects, in tab order */
  projects: WebProject[];
  /** the project in view */
  project: WebProject | undefined;
  /** its slug: the one asked for until the board has answered for it */
  slug: string;
  /** the cards shown are the daemon's latest answer for the project in view */
  fresh: boolean;
  setProject: (slug: string) => void;
  /** every card of the project in view by cardKey(), archived ones included */
  byKey: Map<string, WebCard>;
  byColumn: Record<Column, WebCard[]>;
  archived: WebCard[];
  /** your own columns */
  lanes: WebLane[];
  /** every column, in display order */
  columns: Column[];
  refetch: () => Promise<void>;
  /** the poll pauses while a card is in the air */
  setDragging: (dragging: boolean) => void;
  /**
   * The ONE write path: await the request, then refetch whether it succeeded
   * or not (pessimistic — the board is what the server says). Resolves to the
   * error (its message is the server's own sentence) or null; the same
   * sentence is parked in `lastError` for the chrome's status corner.
   */
  mutate: (fn: () => Promise<unknown>) => Promise<Error | null>;
  lastError: string | null;
}

interface Answer {
  asked: string;
  board: WebBoard;
}

export function useBoard(): BoardModel {
  const draggingRef = useRef(false);
  const [lastError, setLastError] = useState<string | null>(null);
  const [asked, setAsked] = useState(() => readLS(PROJECT_KEY) ?? "");
  const seen = useRef(new Map<string, WebBoard>());

  const setDragging = useCallback((d: boolean) => {
    draggingRef.current = d;
  }, []);

  const { data, error, refetch } = usePoll<Answer>(
    async (signal) => {
      const board = await fetchBoard(asked, signal);
      seen.current.set(board.project, board);
      return { asked, board };
    },
    BOARD_POLL_MS,
    { pauseWhen: () => draggingRef.current, pauseWhenHidden: true },
  );

  const setProject = useCallback((slug: string) => {
    setAsked(slug);
    writeLS(PROJECT_KEY, slug || null);
  }, []);

  const mounted = useRef(false);
  useEffect(() => {
    if (!mounted.current) {
      mounted.current = true;
      return;
    }
    void refetch();
  }, [asked, refetch]);

  useEffect(() => {
    if (data && data.asked === asked && data.board.project !== asked) setProject(data.board.project);
  }, [data, asked, setProject]);

  const mutate = useCallback(
    async (fn: () => Promise<unknown>): Promise<Error | null> => {
      try {
        await fn();
        setLastError(null);
        await refetch();
        return null;
      } catch (e) {
        const err = e instanceof Error ? e : new Error(String(e));
        setLastError(err.message);
        await refetch();
        return err;
      }
    },
    [refetch],
  );

  const refetchBoard = useCallback(async () => {
    await refetch();
  }, [refetch]);

  const board = useMemo<WebBoard | undefined>(() => {
    const latest = data?.board;
    if (!latest || latest.project === asked || data.asked === asked) return latest;
    const before = seen.current.get(asked);
    return {
      ...latest,
      project: asked,
      threads: before?.threads ?? [],
      lanes: before?.lanes ?? [],
      columns: before?.columns ?? [...COLUMNS],
    };
  }, [data, asked]);

  const { byKey, byColumn, archived, lanes, columns } = useMemo(() => {
    const key = new Map<string, WebCard>();
    for (const c of board?.threads ?? []) key.set(cardKey(c), c);
    const ls = board?.lanes ?? [];
    const { byColumn: cols, archived: arch } = bucketCards(board?.threads ?? [], ls);
    const order = columnOrder(board?.columns ?? [], ls.map((l) => l.id));
    return { byKey: key, byColumn: cols, archived: arch, lanes: ls, columns: order };
  }, [board]);

  const projects = board?.projects ?? NO_PROJECTS;
  const slug = board?.project ?? asked;

  return {
    board,
    error,
    projects,
    project: projects.find((p) => p.slug === slug),
    slug,
    fresh: data !== undefined && data.board.project === slug,
    setProject,
    byKey,
    byColumn,
    archived,
    lanes,
    columns,
    refetch: refetchBoard,
    setDragging,
    mutate,
    lastError,
  };
}

const NO_PROJECTS: WebProject[] = [];
