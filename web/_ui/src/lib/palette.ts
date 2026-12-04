import { laneId } from "./columns.ts";
import { columnOf, dirBase } from "./format.ts";
import { fuzzyMatch, parseTerms } from "./jobSearch.ts";
import { projectToken, statusToken, type StatusToken } from "./status.ts";
import type { WebCard, WebLane, WebProject } from "./types.ts";

/** One row of the command palette: a card of the project in view, or
 *  another open project. */
export interface PaletteItem {
  /** `t<thread id>` for a card, `p:<slug>` for a project */
  key: string;
  /** the card's thread; 0 for a project */
  thread: number;
  /** the project a pick switches to; "" for a card */
  project: string;
  title: string;
  /** a project's label and its folder's last piece */
  subtitle: string;
  token: StatusToken;
  /** the column the board shows it in: a state, a lane's name, ARCHIVED; PROJECT for a project */
  column: string;
  /** where a match outside the title came from (a link, a dir, a model…) */
  why?: string;
  score: number;
}

export interface PaletteSource {
  cards: readonly WebCard[];
  lanes: readonly WebLane[];
  projects: readonly WebProject[];
  /** the slug of the project in view */
  project: string;
}

/** The field weights: what a word is worth when found in each. */
const W = {
  titleExact: 150,
  titlePrefix: 120,
  title: 100,
  slug: 90,
  label: 70,
  dirBase: 60,
  column: 50,
  status: 50,
  dir: 40,
  model: 40,
  link: 35,
  tool: 30,
  fuzzy: 20,
} as const;

const ARCHIVED_TOKEN: StatusToken = { text: "■ archived", variant: "done" };

const MAX_ITEMS = 60;

/**
 * Every card of the project in view, then every other open project, as the
 * palette lists them — in board order (archived last) when `query` is empty,
 * else those every word of the query is found in, best first. A word counts
 * where it is found: the title most (a prefix more, the whole more still),
 * then a project's slug and label, the directory, the column or lane, the
 * status words ("needs you", "working", "done", "archived"…), the model, a
 * link, the tool pi is in; a title the word only abbreviates (its initials,
 * or letters in order within one of its words) counts least.
 */
export function searchPalette(src: PaletteSource, query: string, limit = MAX_ITEMS): PaletteItem[] {
  const terms = parseTerms(query);
  const laneName = new Map(src.lanes.map((l) => [l.id, l.name]));
  const ordered = [...src.cards.filter((c) => !c.archived), ...src.cards.filter((c) => c.archived)];
  const items: PaletteItem[] = [];
  for (const c of ordered) {
    const column = columnLabel(c, laneName);
    const token = c.archived ? ARCHIVED_TOKEN : statusToken(c);
    const row = itemOf({ key: `t${c.id}`, thread: c.id, project: "", title: c.name, subtitle: "", token, column }, cardFields(c, column, token), terms);
    if (row) items.push(row);
  }
  for (const p of src.projects) {
    if (p.slug === src.project) continue;
    const token = projectToken(p);
    const subtitle = [p.label ?? "", dirBase(p.dir)].filter(Boolean).join(" · ");
    const row = itemOf({ key: `p:${p.slug}`, thread: 0, project: p.slug, title: p.name, subtitle, token, column: "PROJECT" }, projectFields(p, token), terms);
    if (row) items.push(row);
  }
  if (terms.length > 0) items.sort((a, b) => b.score - a.score);
  return items.slice(0, limit);
}

function columnLabel(c: WebCard, laneName: Map<number, string>): string {
  if (c.archived) return "ARCHIVED";
  const col = columnOf(c);
  const lane = laneId(col);
  if (lane !== null) return laneName.get(lane) ?? "LANE";
  return col.toUpperCase();
}

function itemOf(row: Omit<PaletteItem, "score" | "why">, fields: readonly Field[], terms: readonly string[]): PaletteItem | null {
  let score = 0;
  let why: string | undefined;
  for (const term of terms) {
    const hit = bestField(fields, row.title, term);
    if (!hit) return null;
    score += hit.score;
    if (hit.why && !why) why = hit.why;
  }
  return { ...row, why, score };
}

interface Field {
  text: string;
  weight: number;
  /** shown as the reason when this field made the match */
  why?: string;
}

const words = (tokenText: string) => tokenText.replace(/^\S+\s/, ""); // the words, not the glyph

function cardFields(c: WebCard, column: string, token: StatusToken): Field[] {
  const out: Field[] = [
    { text: column, weight: W.column },
    { text: c.state, weight: W.status },
    { text: words(token.text), weight: W.status },
  ];
  if (token.detail) out.push({ text: words(token.detail), weight: W.tool, why: token.detail });
  if (c.pi?.error) out.push({ text: c.pi.error, weight: W.tool, why: c.pi.error });
  if (c.model) out.push({ text: c.model, weight: W.model, why: c.model });
  for (const url of [c.issue ?? "", ...(c.prs ?? [])]) {
    if (!url) continue;
    const shown = url.replace(/^https?:\/\//, "");
    out.push({ text: shown, weight: W.link, why: shown });
  }
  return out;
}

function projectFields(p: WebProject, token: StatusToken): Field[] {
  const out: Field[] = [
    { text: p.slug, weight: W.slug },
    { text: "project", weight: W.column },
    { text: words(token.text), weight: W.status },
  ];
  if (p.label) out.push({ text: p.label, weight: W.label });
  if (p.dir) {
    out.push({ text: dirBase(p.dir), weight: W.dirBase, why: p.dir });
    out.push({ text: p.dir, weight: W.dir, why: p.dir });
  }
  if (p.model) out.push({ text: p.model, weight: W.model, why: p.model });
  return out;
}

/** The field the term is worth most in, or null when it is nowhere. */
function bestField(fields: readonly Field[], title: string, term: string): { score: number; why?: string } | null {
  const lowTitle = title.toLowerCase();
  if (lowTitle === term) return { score: W.titleExact };
  if (lowTitle.startsWith(term)) return { score: W.titlePrefix };
  let best: { score: number; why?: string } | null = lowTitle.includes(term) ? { score: W.title } : null;
  for (const f of fields) {
    if (f.weight <= (best?.score ?? 0)) continue;
    if (f.text.toLowerCase().includes(term)) best = { score: f.weight, why: f.why };
  }
  if (best) return best;
  if (fuzzyTitle(lowTitle, term)) return { score: W.fuzzy };
  return null;
}

/** A loose match that still means something: the term is the title's word
 *  initials ("swr" → "Stripe webhooks retry") or its letters in order within
 *  one word ("rlmt" → "rate-limits"), never letters scattered across words. */
function fuzzyTitle(title: string, term: string): boolean {
  const parts = title.split(/[\s\-_·/.]+/).filter(Boolean);
  const initials = parts.map((w) => w[0]).join("");
  return initials.startsWith(term) || parts.some((w) => fuzzyMatch(w, term));
}
