import { useEffect, useRef, useState } from "react";
import { Terminal } from "@xterm/xterm";
import { FitAddon } from "@xterm/addon-fit";
import { WebLinksAddon } from "@xterm/addon-web-links";
import "@xterm/xterm/css/xterm.css";

import { isOpenClick, openExternal } from "../../lib/links.ts";
import { metaKeySequence } from "../../lib/paneKeys.ts";

export const SESSION_ENDED = "session ended — reactivate to continue";

/** URLs in the pane — plain text (web-links addon) or OSC 8 hyperlinks —
 *  open in the browser on ⌘-click, as in any macOS terminal. */
export function activatePaneLink(e: Pick<MouseEvent, "metaKey" | "ctrlKey">, url: string, onOpen?: (url: string) => void): void {
  if (isOpenClick(e) && openExternal(url)) onOpen?.(url);
}

/** `ws(s)://<host>/api/term?slug=…[&thread=N]` — same origin, so the vite
 *  proxy and the embedded server both work. thread 0 is the job's first tab. */
export function termSocketUrl(slug: string, thread = 0, loc: Pick<Location, "protocol" | "host"> = window.location): string {
  const proto = loc.protocol === "https:" ? "wss:" : "ws:";
  return `${proto}//${loc.host}/api/term?slug=${encodeURIComponent(slug)}${thread ? `&thread=${thread}` : ""}`;
}

/** Resolve a `:root` custom property to its computed string (hex primitives
 *  only — color-mix() does not resolve on custom properties). */
function cssVar(name: string, fallback: string): string {
  if (typeof getComputedStyle !== "function") return fallback;
  const v = getComputedStyle(document.documentElement).getPropertyValue(name).trim();
  return v && !v.includes("(") ? v : fallback;
}

function readTheme() {
  const light = document.documentElement.dataset.theme === "light";
  return {
    background: cssVar("--term-bg", light ? "#f6f5fb" : "#0a0a0f"),
    foreground: cssVar("--term-fg", light ? "#1c1b22" : "#e4e4ea"),
    cursor: cssVar("--ac", "#8b6cff"),
    cursorAccent: cssVar("--term-bg", light ? "#f6f5fb" : "#0a0a0f"),
    selectionBackground: cssVar("--term-sel", light ? "#cdc2ff" : "#3a2f73"),
  };
}

export interface TerminalPaneProps {
  slug: string;
  /** the tab shown: a thread id, 0 (default) for the job's first */
  thread?: number;
  /** true whenever a tmux session can exist — an opened draft (pi at its
   *  prompt), working and blocked jobs, whose session stays even after pi
   *  exits (dead pane, last screen); false for done jobs, whose session was
   *  killed: the pane shows the ended banner without connecting */
  attach: boolean;
  onOpenLink?: (url: string) => void;
}

interface Ended {
  code: number | null;
}

/**
 * An xterm over the daemon's attach socket. Binary frames are pty bytes both
 * ways; text frames are JSON (`resize` out right after open and on every
 * fit, `exit` in right before the server closes). A 404/409 before the
 * upgrade closes the socket at once, which lands in the same banner.
 */
export function TerminalPane({ slug, thread = 0, attach, onOpenLink }: TerminalPaneProps) {
  const hostRef = useRef<HTMLDivElement | null>(null);
  const onOpenLinkRef = useRef(onOpenLink);
  onOpenLinkRef.current = onOpenLink;
  const [ended, setEnded] = useState<Ended | null>(attach ? null : { code: null });
  const [connected, setConnected] = useState(false);

  useEffect(() => {
    setEnded(attach ? null : { code: null });
    setConnected(false);
    if (!attach) return;
    const host = hostRef.current;
    if (!host) return;

    const activate = (e: MouseEvent, url: string) => activatePaneLink(e, url, (u) => onOpenLinkRef.current?.(u));
    const term = new Terminal({
      fontFamily: "'IBM Plex Mono', Menlo, Monaco, monospace",
      fontSize: 12,
      lineHeight: 1.2,
      cursorBlink: true,
      scrollback: 5000,
      allowProposedApi: true,
      theme: readTheme(),
      linkHandler: { activate },
    });
    const fit = new FitAddon();
    term.loadAddon(fit);
    term.loadAddon(new WebLinksAddon(activate));
    term.open(host);

    const ws = new WebSocket(termSocketUrl(slug, thread));
    ws.binaryType = "arraybuffer";
    const encoder = new TextEncoder();
    let closed = false;

    const sendResize = () => {
      if (ws.readyState !== WebSocket.OPEN) return;
      ws.send(JSON.stringify({ type: "resize", cols: term.cols, rows: term.rows }));
    };
    const refit = () => {
      try {
        fit.fit();
      } catch {
        // the host can be display:none for a frame while the panel animates
      }
      sendResize();
    };

    ws.onopen = () => {
      setConnected(true);
      refit();
      term.focus();
    };
    ws.onmessage = (ev: MessageEvent<ArrayBuffer | string>) => {
      if (typeof ev.data === "string") {
        try {
          const msg = JSON.parse(ev.data) as { type?: string; code?: number };
          if (msg.type === "exit") setEnded({ code: typeof msg.code === "number" ? msg.code : null });
        } catch {
          // not for us
        }
        return;
      }
      term.write(new Uint8Array(ev.data));
    };
    ws.onclose = () => {
      closed = true;
      setConnected(false);
      setEnded((e) => e ?? { code: null });
    };
    ws.onerror = () => {
      // close follows; the banner comes from onclose
    };

    const dataSub = term.onData((d) => {
      if (ws.readyState === WebSocket.OPEN) ws.send(encoder.encode(d));
    });
    const binSub = term.onBinary((d) => {
      if (ws.readyState !== WebSocket.OPEN) return;
      const bytes = new Uint8Array(d.length);
      for (let i = 0; i < d.length; i++) bytes[i] = d.charCodeAt(i) & 0xff;
      ws.send(bytes);
    });
    // ⌘← / ⌘→ → line start / end, ⌘⌫ → the line gone (lib/paneKeys.ts). The
    // handler sees keydown, keypress and keyup: the bytes go on keydown; every
    // phase is kept from xterm, which would drop the key (or send a lone
    // backspace), and from WebKit, which would move the caret of the hidden
    // textarea instead.
    term.attachCustomKeyEventHandler((ev) => {
      const seq = metaKeySequence(ev, term.modes.applicationCursorKeysMode);
      if (seq === null) return true;
      ev.preventDefault();
      if (ev.type === "keydown" && ws.readyState === WebSocket.OPEN) ws.send(encoder.encode(seq));
      return false;
    });

    const ro = typeof ResizeObserver === "function" ? new ResizeObserver(() => refit()) : null;
    ro?.observe(host);
    window.addEventListener("resize", refit);
    const themeObs =
      typeof MutationObserver === "function"
        ? new MutationObserver(() => {
            term.options.theme = readTheme();
          })
        : null;
    themeObs?.observe(document.documentElement, { attributes: true, attributeFilter: ["data-theme", "data-accent"] });
    refit();

    return () => {
      window.removeEventListener("resize", refit);
      ro?.disconnect();
      themeObs?.disconnect();
      dataSub.dispose();
      binSub.dispose();
      if (!closed) {
        try {
          ws.close();
        } catch {
          // already gone
        }
      }
      term.dispose();
    };
  }, [slug, thread, attach]);

  return (
    <div className={"term-pane" + (ended ? " ended" : "") + (connected ? " connected" : "")} data-no-drag>
      <div className="term-host" ref={hostRef} />
      {ended ? (
        <div className="term-ended" role="status">
          {SESSION_ENDED}
          {ended.code !== null ? <span className="code"> · exit {ended.code}</span> : null}
        </div>
      ) : null}
    </div>
  );
}
