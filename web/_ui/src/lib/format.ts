import { COLUMNS, laneColumn, type Column, type StateColumn } from "./columns.ts";
import type { WebCard, WebLane, WebProject } from "./types.ts";

/** The eight card colours, at the names the server's colour routes accept. */
export const JOB_COLORS = [
  "red",
  "blue",
  "green",
  "yellow",
  "purple",
  "orange",
  "pink",
  "cyan",
] as const;
export type JobColor = (typeof JOB_COLORS)[number];

export function isJobColor(c: string | undefined | null): c is JobColor {
  return !!c && (JOB_COLORS as readonly string[]).includes(c);
}

/** `var(--job-<color>)` for a coloured card or project, "" otherwise. Callers must OMIT
 *  the CSS property on "" so the stylesheet's fallback applies. */
export function jobColorVar(j: { color?: string } | null | undefined): string {
  const c = j?.color;
  return isJobColor(c) ? `var(--job-${c})` : "";
}

export function cardColorVar(card: Pick<WebCard, "color">, project: Pick<WebProject, "color"> | undefined): string {
  return jobColorVar(card) || jobColorVar(project);
}

/** A stable tint for a name (the card's dir tag): djb2 over the string, into
 *  the job palette, so the same directory is the same colour on every card. */
export function nameColorVar(name: string | undefined | null): string {
  if (!name) return "";
  let h = 5381;
  for (let i = 0; i < name.length; i++) {
    h = (h * 33 + name.charCodeAt(i)) >>> 0;
  }
  return `var(--job-${JOB_COLORS[h % JOB_COLORS.length]})`;
}

/** Last path component of a directory, with a leading `~` left readable. */
export function dirBase(dir: string | undefined | null): string {
  if (!dir) return "";
  const trimmed = dir.replace(/\/+$/, "");
  const i = trimmed.lastIndexOf("/");
  return i < 0 ? trimmed : trimmed.slice(i + 1) || trimmed;
}

/** "Ns" / "Nm" / "Nh" / "Nd" since a unix-SECONDS stamp; "" for a missing one. */
export function age(unixSeconds: number | undefined | null): string {
  if (!unixSeconds) return "";
  const s = Math.max(0, Math.floor(Date.now() / 1000 - unixSeconds));
  if (s < 60) return s + "s";
  if (s < 3600) return Math.floor(s / 60) + "m";
  if (s < 86400) return Math.floor(s / 3600) + "h";
  return Math.floor(s / 86400) + "d";
}

/** When a message was said: the clock for today, the date in front of it
 *  for any other day; "" without a time. */
export function clockLabel(unixSeconds: number | undefined | null, now = Date.now()): string {
  if (!unixSeconds) return "";
  const d = new Date(unixSeconds * 1000);
  const time = d.toLocaleTimeString([], { hour: "2-digit", minute: "2-digit" });
  const n = new Date(now);
  const sameDay = d.getFullYear() === n.getFullYear() && d.getMonth() === n.getMonth() && d.getDate() === n.getDate();
  return sameDay ? time : `${d.toLocaleDateString([], { month: "short", day: "numeric" })} ${time}`;
}

export function columnFor(state: string): StateColumn {
  return (COLUMNS as readonly string[]).includes(state) ? (state as StateColumn) : "draft";
}

/** The column the board shows a card in: its lane when parked, else its state's. */
export function columnOf(card: Pick<WebCard, "state" | "lane">): Column {
  return card.lane ? laneColumn(card.lane) : columnFor(card.state);
}

export interface BoardBuckets {
  byColumn: Record<Column, WebCard[]>;
  archived: WebCard[];
}

/** Archived cards go to the drawer; everything else to the column the board
 *  shows it in. Server order is preserved within each bucket; every lane
 *  given gets a bucket, cards or not. */
export function bucketCards(cards: readonly WebCard[], lanes: readonly WebLane[] = []): BoardBuckets {
  const byColumn = Object.fromEntries([
    ...COLUMNS.map((c) => [c, [] as WebCard[]]),
    ...lanes.map((l) => [laneColumn(l.id), [] as WebCard[]]),
  ]) as Record<Column, WebCard[]>;
  const archived: WebCard[] = [];
  for (const c of cards) {
    if (c.archived) {
      archived.push(c);
      continue;
    }
    const col = columnOf(c);
    (byColumn[col] ??= []).push(c);
  }
  return { byColumn, archived };
}
