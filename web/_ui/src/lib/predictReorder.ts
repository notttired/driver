import type { Column } from "./columns.ts";
import { bucketCards } from "./format.ts";
import type { WebCard } from "./types.ts";

/** A column's cards, by thread id, in server order (archived entries never count). */
export function columnIds(cards: readonly WebCard[], column: Column): number[] {
  return (bucketCards(cards).byColumn[column] ?? []).map((c) => c.id);
}

/**
 * What the board payload will look like once the server has applied a
 * same-column reorder: the column's members in the posted order, every other
 * position untouched, the same card OBJECTS. Null when the posted order and the
 * client's picture of the column disagree in any way — the caller then falls
 * back to a plain refetch rather than painting a guess.
 */
export function predictReorderedCards(
  cards: readonly WebCard[],
  column: Column,
  ids: readonly number[],
): WebCard[] | null {
  const members = bucketCards(cards).byColumn[column] ?? [];

  const byId = new Map<number, WebCard>();
  for (const c of members) byId.set(c.id, c);

  const reordered: WebCard[] = [];
  for (const id of ids) {
    const c = byId.get(id);
    if (c) reordered.push(c);
  }
  if (reordered.length !== ids.length) return null;
  if (members.length !== reordered.length) return null;

  const memberSet = new Set<WebCard>(members);
  let i = 0;
  const out: WebCard[] = [];
  for (const c of cards) {
    if (memberSet.has(c)) out.push(reordered[i++] as WebCard);
    else out.push(c);
  }
  return out;
}
