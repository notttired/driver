import type { WebCard } from "./types.ts";

/**
 * The board's identity for a card: its thread's id, as text. Every React
 * key, every dnd-kit id and every "which card is open" lookup goes through
 * this.
 */
export function cardKey(c: Pick<WebCard, "id">): string {
  return String(c.id);
}

/** The thread id behind a board key; 0 for anything that is not one. */
export function threadOfKey(key: string): number {
  const id = Number(key);
  return Number.isInteger(id) && id > 0 ? id : 0;
}
