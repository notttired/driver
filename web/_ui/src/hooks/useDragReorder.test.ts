import { act, renderHook } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";
import type { Active, ClientRect, DragEndEvent, DragStartEvent, DroppableContainer } from "@dnd-kit/core";

import { COLUMNS } from "../lib/columns.ts";
import { bucketCards } from "../lib/format.ts";
import type { WebCard } from "../lib/types.ts";
import { makeBoard, makeCard, makeProject } from "../test/fixtures.ts";
import type { BoardModel } from "./useBoard.ts";
import { boardCollisionDetection, columnDropId, columnSortId, shouldStartDrag, useDragReorder } from "./useDragReorder.ts";

describe("shouldStartDrag", () => {
  it("lets a press on a control marked data-drag start one, and on any other control not", () => {
    document.body.innerHTML = `
      <div class="col-head"><button class="lane-name" data-drag>later</button><span class="n">1</span>
        <button class="lane-remove">✕</button><input class="lane-input" /></div>`;
    expect(shouldStartDrag(document.querySelector(".lane-name"))).toBe(true);
    expect(shouldStartDrag(document.querySelector(".n"))).toBe(true);
    expect(shouldStartDrag(document.querySelector(".lane-remove"))).toBe(false);
    expect(shouldStartDrag(document.querySelector(".lane-input"))).toBe(false);
    document.body.innerHTML = "";
  });
});

const rect = (left: number, width: number, height: number): ClientRect => ({
  left,
  right: left + width,
  width,
  top: 88,
  bottom: 88 + height,
  height,
});

// four columns 200px wide at a 12px gap; BLOCKED and DONE are tall, the rest short
const COLUMN_RECTS = {
  draft: rect(16, 200, 120),
  working: rect(228, 200, 120),
  blocked: rect(440, 200, 1400),
  done: rect(652, 200, 1600),
  "lane:3": rect(864, 200, 120),
} as const;

function args(activeId: string, pointerX: number, collisionRect: ClientRect) {
  const containers: DroppableContainer[] = [];
  const rects = new Map<string, ClientRect>();
  for (const [col, r] of Object.entries(COLUMN_RECTS)) {
    for (const id of [columnSortId(col as keyof typeof COLUMN_RECTS), columnDropId(col as keyof typeof COLUMN_RECTS)]) {
      containers.push({ id, disabled: false, data: { current: {} }, node: { current: null }, rect: { current: r } } as unknown as DroppableContainer);
      rects.set(id, r);
    }
  }
  containers.push({ id: "some-card", disabled: false, data: { current: {} }, node: { current: null }, rect: { current: rect(448, 184, 60) } } as unknown as DroppableContainer);
  rects.set("some-card", rect(448, 184, 60));
  return {
    active: { id: activeId, data: { current: {} }, rect: { current: { initial: null, translated: null } } } as unknown as Active,
    collisionRect,
    droppableRects: rects,
    droppableContainers: containers,
    pointerCoordinates: { x: pointerX, y: 100 },
  };
}

describe("boardCollisionDetection — a column in the air", () => {
  it("lands by horizontal position alone, so tall neighbours are no further than short ones", () => {
    // the short lane dragged to sit between the two tall columns: the pointer is just past DONE's left edge
    const hits = boardCollisionDetection(args(columnSortId("lane:3"), 700, rect(600, 200, 120)));
    expect(hits[0]?.id).toBe(columnSortId("done"));
    expect(hits.map((h) => h.id)).not.toContain(columnDropId("done"));
    expect(hits.map((h) => h.id)).not.toContain("some-card");
    // nearer BLOCKED's centre than DONE's: BLOCKED
    expect(boardCollisionDetection(args(columnSortId("lane:3"), 600, rect(500, 200, 120)))[0]?.id).toBe(columnSortId("blocked"));
    // without a pointer (keyboard), the dragged column's own centre decides
    const noPointer = { ...args(columnSortId("lane:3"), 0, rect(500, 200, 120)), pointerCoordinates: null };
    expect(boardCollisionDetection(noPointer)[0]?.id).toBe(columnSortId("blocked"));
  });

  it("never offers a column's sort slot to a card", () => {
    const hits = boardCollisionDetection(args("some-card", 740, rect(640, 184, 60)));
    expect(hits.map((h) => h.id)).toContain(columnDropId("done"));
    expect(hits.some((h) => String(h.id).startsWith("colsort:"))).toBe(false);
  });
});

describe("a card dropped on another column", () => {
  const posts: Array<{ path: string; body: unknown }> = [];
  const model = (cards: WebCard[]): BoardModel => {
    const { byColumn, archived } = bucketCards(cards);
    return {
      board: makeBoard({ projects: [makeProject({ slug: "multi" })], threads: cards }),
      error: undefined,
      projects: [],
      project: undefined,
      slug: "multi",
      fresh: true,
      setProject: () => {},
      byKey: new Map(cards.map((c) => [String(c.id), c])),
      byColumn,
      archived,
      lanes: [],
      columns: [...COLUMNS],
      refetch: async () => {},
      setDragging: () => {},
      mutate: async (fn) => {
        await fn();
        return null;
      },
      lastError: null,
    };
  };
  const drop = async (cards: WebCard[], card: number, on: string, onOpenJob = vi.fn()) => {
    posts.length = 0;
    vi.stubGlobal(
      "fetch",
      vi.fn(async (url: string, init?: RequestInit) => {
        posts.push({ path: url, body: JSON.parse(String(init?.body ?? "{}")) });
        return new Response(JSON.stringify({ ok: true }), { status: 200 });
      }),
    );
    const { result } = renderHook(() => useDragReorder({ board: model(cards), onOpenJob }));
    act(() => result.current.onDragStart({ active: { id: String(card) } } as DragStartEvent));
    await act(async () => {
      result.current.onDragEnd({ active: { id: String(card) }, over: { id: on } } as DragEndEvent);
    });
    vi.unstubAllGlobals();
    return onOpenJob;
  };
  const cards = [
    makeCard({ id: 3, name: "A", state: "working", live: true, pi: { state: "working", ts: 1 } }),
    makeCard({ id: 4, name: "B", state: "blocked", live: true, pi: { state: "idle", ts: 1 } }),
    makeCard({ id: 5, name: "C", state: "done" }),
    makeCard({ id: 6, name: "D", state: "draft" }),
  ];

  it("a working card dragged to BLOCKED posts stop for that thread", async () => {
    await drop(cards, 3, columnDropId("blocked"));
    expect(posts).toEqual([{ path: "/api/stop", body: { slug: "multi", thread: 3 } }]);
  });

  it("each drag calls its thread's verb: done, reactivate, archive, start, park", async () => {
    await drop(cards, 4, columnDropId("done"));
    expect(posts).toEqual([{ path: "/api/done", body: { slug: "multi", thread: 4 } }]);
    await drop(cards, 5, columnDropId("working"));
    expect(posts).toEqual([{ path: "/api/reactivate", body: { slug: "multi", thread: 5 } }]);
    await drop(cards, 5, columnDropId("archived"));
    expect(posts).toEqual([{ path: "/api/archive", body: { slug: "multi", thread: 5 } }]);
    await drop(cards, 6, columnDropId("working"));
    expect(posts).toEqual([{ path: "/api/queue", body: { slug: "multi", thread: 6 } }]);
    await drop(cards, 3, columnDropId("lane:9"));
    expect(posts).toEqual([{ path: "/api/job/lane", body: { slug: "multi", thread: 3, lane: 9 } }]);
  });

  it("a waiting card dragged to WORKING opens it and writes nothing; a drop with no meaning writes nothing", async () => {
    const opened = await drop(cards, 4, columnDropId("working"));
    expect(opened).toHaveBeenCalledWith("4");
    expect(posts).toEqual([]);
    await drop(cards, 3, columnDropId("done"));
    expect(posts).toEqual([]);
  });

  it("a card dropped on another in its own column posts the column's new order, by thread", async () => {
    const drafts = [makeCard({ id: 6, state: "draft" }), makeCard({ id: 7, state: "draft" }), makeCard({ id: 8, state: "draft" })];
    await drop(drafts, 8, "6");
    expect(posts).toEqual([{ path: "/api/reorder", body: { slug: "multi", column: "draft", threads: [8, 6, 7] } }]);
  });
});
