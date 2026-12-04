import { describe, expect, it } from "vitest";

import { columnIds, predictReorderedCards } from "./predictReorder.ts";
import { makeCard } from "../test/fixtures.ts";

const cards = [
  makeCard({ id: 1, state: "draft" }),
  makeCard({ id: 2, state: "working" }),
  makeCard({ id: 3, state: "draft" }),
  makeCard({ id: 9, state: "draft", archived: true }),
  makeCard({ id: 4, state: "draft" }),
];

describe("columnIds", () => {
  it("lists a column's cards in payload order, skipping archived ones", () => {
    expect(columnIds(cards, "draft")).toEqual([1, 3, 4]);
    expect(columnIds(cards, "working")).toEqual([2]);
    expect(columnIds(cards, "done")).toEqual([]);
  });
});

describe("predictReorderedCards", () => {
  it("rewrites the column's slots in the new order and leaves other cards in place", () => {
    const out = predictReorderedCards(cards, "draft", [4, 1, 3]);
    expect(out?.map((c) => c.id)).toEqual([4, 2, 1, 9, 3]);
    // same objects, not copies
    expect(out?.[0]).toBe(cards[4]);
  });

  it("is a no-op for the current order", () => {
    const out = predictReorderedCards(cards, "draft", [1, 3, 4]);
    expect(out?.map((c) => c.id)).toEqual(cards.map((c) => c.id));
  });

  it("refuses a set of cards that does not match the column", () => {
    expect(predictReorderedCards(cards, "draft", [1, 3])).toBeNull();
    expect(predictReorderedCards(cards, "draft", [1, 3, 4, 2])).toBeNull();
    expect(predictReorderedCards(cards, "draft", [1, 3, 77])).toBeNull();
    expect(predictReorderedCards(cards, "working", [1])).toBeNull();
  });

  it("handles an empty column", () => {
    expect(predictReorderedCards(cards, "done", [])).toEqual(cards);
  });
});
