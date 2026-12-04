// The drag table (DESIGN.md "board rules"): what dropping a card from one
// column onto another does. This module is the ONLY place that knowledge
// lives — the drop highlighting, the drop handler and the tests all read it.

import {
  archiveThread,
  doneThread,
  LANE_ENDPOINT,
  reactivateThread,
  setCardLane,
  startThread,
  stopThread,
  SUBMIT_ENDPOINT,
  type CardRef,
} from "../api/client.ts";
import { isParking, laneId, type Column, type StateColumn } from "./columns.ts";

export { LANE_ENDPOINT, SUBMIT_ENDPOINT };

export const ARCHIVED = "archived" as const;
export type DropColumn = Column | typeof ARCHIVED;

export interface PostMove {
  kind: "post";
  endpoint: string;
  run: (card: CardRef) => Promise<unknown>;
}

/** Open the card's overlay instead of writing anything (blocked → working, and
 *  draft → working for a draft whose pi is already open). */
export interface OpenMove {
  kind: "open";
}

/** What the table cannot know from the columns alone. */
export interface MoveContext {
  /** the dragged card has a pi session (WebCard.opened) */
  opened?: boolean;
  /** the column the dragged card's state names — the one place a parked card can go back to */
  state?: StateColumn;
}

export interface ReorderMove {
  kind: "reorder";
}

export type Move = PostMove | OpenMove | ReorderMove;

const post = (endpoint: string, run: (card: CardRef) => Promise<unknown>): PostMove => ({
  kind: "post",
  endpoint,
  run,
});

export const TRANSITIONS: Readonly<
  Record<StateColumn, Readonly<Partial<Record<DropColumn, Move>>>>
> = {
  draft: {
    working: post(SUBMIT_ENDPOINT, (card) => startThread(card)),
  },
  working: {
    blocked: post("/api/stop", (card) => stopThread(card)),
  },
  blocked: {
    done: post("/api/done", (card) => doneThread(card)),
    working: { kind: "open" },
  },
  done: {
    working: post("/api/reactivate", (card) => reactivateThread(card)),
    blocked: post("/api/reactivate", (card) => reactivateThread(card)),
    [ARCHIVED]: post("/api/archive", (card) => archiveThread(card)),
  },
};

/** Adjacency derived from the table: which targets light up for a source. */
export const MOVES: Readonly<Record<StateColumn, readonly DropColumn[]>> = Object.freeze(
  Object.fromEntries(
    (Object.keys(TRANSITIONS) as StateColumn[]).map((from) => [
      from,
      Object.freeze(Object.keys(TRANSITIONS[from]) as DropColumn[]),
    ]),
  ) as Record<StateColumn, readonly DropColumn[]>,
);

export function resolveMove(from: Column, to: DropColumn, ctx: MoveContext = {}): Move | null {
  if (from === to) return { kind: "reorder" };
  // into a lane: park it, whatever it is doing
  const toLane = laneId(to);
  if (toLane !== null) return post(LANE_ENDPOINT, (card) => setCardLane(card, toLane));
  // out of a lane: only back to the column its state names, no state change
  if (isParking(from)) {
    if (to === ARCHIVED || (ctx.state !== undefined && to !== ctx.state)) return null;
    return post(LANE_ENDPOINT, (card) => setCardLane(card, 0));
  }
  // an opened draft has nothing to submit: to WORKING means go talk to it
  if (from === "draft" && to === "working" && ctx.opened) return { kind: "open" };
  const row = (TRANSITIONS as Record<string, Record<string, Move> | undefined>)[from];
  if (row === undefined) return null;
  // own-property check: "constructor"/"toString" as a target must not resolve
  if (!Object.prototype.hasOwnProperty.call(row, to)) return null;
  return row[to] ?? null;
}

export function isLegalTarget(from: Column | null, to: DropColumn): boolean {
  if (from === null || from === to) return false;
  return resolveMove(from, to) !== null;
}
