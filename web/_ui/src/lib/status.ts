import type { WebCard, WebProject } from "./types.ts";

export interface StatusToken {
  /** The token itself, glyph included. */
  text: string;
  /** A second, quieter token (the tool a working session is inside). */
  detail?: string;
  title?: string;
  /** Class modifier: `status-<variant>`, beside the column class. */
  variant: "draft" | "ready" | "starting" | "working" | "needs-you" | "dialog" | "exited" | "silent" | "aborted" | "failed" | "done";
}

const MAX_ERROR = 24;

/**
 * The card's status token, from the thread's board state plus what pi last said
 * (DESIGN.md "state derivation"). The COLUMN already says the state; the token
 * says what, inside that state, the thread is doing or waiting for.
 */
export function statusToken(card: Pick<WebCard, "state" | "pi">): StatusToken {
  const pi = card.pi;
  switch (card.state) {
    case "draft":
      // an opened draft: pi at its prompt, waiting for its first message
      if (pi?.state === "ready") return { text: "○ pi open", variant: "ready" };
      if (pi?.state === "starting") return { text: "○ starting", variant: "starting" };
      return { text: "draft", variant: "draft" };
    case "working": {
      if (pi?.state === "starting") return { text: "○ starting", variant: "starting" };
      const out: StatusToken = { text: "● working", variant: "working" };
      if (pi?.tool) out.detail = `⚙ ${pi.tool}`;
      return out;
    }
    case "blocked":
      switch (pi?.state) {
        case "dialog":
          return { text: "? dialog", variant: "dialog" };
        case "exited":
          return { text: "✕ exited", variant: "exited" };
        case "silent":
          return { text: "… silent", variant: "silent" };
        case "aborted":
          return { text: "■ aborted", variant: "aborted" };
        default: {
          if (pi?.error) {
            const err = pi.error.trim().replace(/\.$/, "");
            const text = err.length > MAX_ERROR ? err.slice(0, MAX_ERROR - 1) + "…" : err;
            return { text: `✗ ${text}`, title: pi.error, variant: "failed" };
          }
          // idle — pi is at its prompt waiting for a human (and the fallback
          // for a blocked thread the daemon has no fresher word on)
          return { text: "⚑ needs you", variant: "needs-you" };
        }
      }
    case "done":
      return { text: "✓ done", variant: "done" };
  }
}

export function projectToken(p: Pick<WebProject, "counts">): StatusToken {
  const { working, blocked, draft, done } = p.counts;
  if (working > 0) return { text: `● ${working} working`, variant: "working" };
  if (blocked > 0) return { text: `⚑ ${blocked} need you`, variant: "needs-you" };
  if (draft === 0 && done > 0) return { text: "✓ done", variant: "done" };
  return { text: "nothing running", variant: "draft" };
}
