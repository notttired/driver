import { act, cleanup, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { App } from "../../App.tsx";
import type { WebBoard } from "../../lib/types.ts";
import { makeBoard, makeJob } from "../../test/fixtures.ts";

const NOW = Math.floor(Date.now() / 1000);

function fixtureBoard(): WebBoard {
  return makeBoard({
    daemon: { pid: 4242, started_at: NOW - 3600, last_tick: NOW - 1, live: 2 },
    jobs: [
      makeJob({ slug: "stripe-webhooks", name: "Stripe webhooks retry", dir: "/Users/me/src/payments", color: "blue", state: "draft", has_notes: true }),
      makeJob({ slug: "flaky-ci", dir: "/Users/me/src/platform", state: "draft" }),
      makeJob({
        slug: "search-reindex",
        dir: "/Users/me/src/search",
        state: "working",
        live: true,
        pi: { state: "working", tool: "bash", ts: NOW - 5 },
        threads: [
          {
            id: 3,
            name: "search-reindex",
            live: true,
            pi: { state: "working", tool: "bash", ts: NOW - 5 },
            issue: "https://github.com/acme/search/issues/480",
            prs: ["https://github.com/acme/search/pull/482"],
          },
        ],
      }),
      makeJob({ slug: "onboarding-copy", dir: "/Users/me/src/web", state: "blocked", live: true, pi: { state: "idle", ts: NOW - 100 }, attention: true }),
      makeJob({ slug: "rate-limits", dir: "/Users/me/src/gateway", state: "done", finished_at: NOW - 86400 }),
      makeJob({ slug: "legacy-export", dir: "/Users/me/src/exports", state: "done", finished_at: NOW - 172800 }),
      makeJob({ slug: "spike-graphql-12", display_slug: "spike-graphql", dir: "/Users/me/src/api", state: "done", archived: true }),
    ],
  });
}

const json = (body: unknown, status = 200) =>
  new Response(JSON.stringify(body), { status, headers: { "content-type": "application/json" } });

const requests: string[] = [];
const bodies: Record<string, unknown>[] = [];

function installFetch(board: WebBoard) {
  const fetchMock = vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
    const url = typeof input === "string" ? input : input instanceof URL ? input.href : input.url;
    const u = new URL(url, "http://localhost");
    requests.push(`${init?.method ?? "GET"} ${u.pathname}${u.search}`);
    if (init?.body) bodies.push({ path: u.pathname, ...(JSON.parse(String(init.body)) as Record<string, unknown>) });
    switch (u.pathname) {
      case "/api/board":
        return json(board);
      case "/api/job/form": {
        const slug = u.searchParams.get("slug");
        const job = board.jobs.find((j) => j.slug === slug);
        if (!job) return json({ error: "no such job" }, 404);
        return json({
          slug: job.slug,
          name: job.name ?? "",
          dir: job.dir,
          model: "",
          color: job.color ?? "",
          notes: job.has_notes ? "check staging" : "",
          state: job.state,
          editable: job.state === "draft" && !job.archived,
          archived: !!job.archived,
          mtime: job.mtime,
        });
      }
      case "/api/job/conversation":
        return json({ messages: [], pending: false, rev: "0" });
      case "/api/context/browser":
        return json({ url: "https://x.io/p", title: "A page", text: "the words", selected: true, prompt: "Context from my browser (selected text) — A page\nhttps://x.io/p\n\nthe words" });
      case "/api/settings":
        return json({ version: "test", binary: "/Users/me/bin/driver", home: "/Users/me/.driver", browser: "Google Chrome", serve: "http://127.0.0.1:7781" });
      case "/api/models":
        return json({ models: [{ provider: "anthropic", id: "claude-sonnet-4-5" }], default: "claude-sonnet-4-5" });
      case "/api/dirs":
        return json({ dirs: ["/Users/me/src/payments", "/Users/me/src/platform"] });
      case "/api/job/saveform": {
        const body = JSON.parse(String(init?.body ?? "{}")) as { mtime?: number; slug?: string };
        expect(body.slug).toBe("flaky-ci");
        expect(body.mtime).toBe(board.jobs.find((j) => j.slug === "flaky-ci")?.mtime);
        return json({ ok: true, mtime: (body.mtime ?? 0) + 1 });
      }
      default:
        return json({ ok: true });
    }
  });
  vi.stubGlobal("fetch", fetchMock);
  return fetchMock;
}

const findColumn = (col: string) =>
  waitFor(() => {
    const el = document.querySelector<HTMLElement>(`.col[data-col="${col}"]`);
    if (!el) throw new Error(`no column ${col}`);
    return el;
  });

describe("BoardView (DOM smoke test)", () => {
  beforeEach(() => {
    requests.length = 0;
    bodies.length = 0;
    installFetch(fixtureBoard());
  });
  afterEach(() => {
    cleanup();
    vi.unstubAllGlobals();
    localStorage.clear();
  });

  it("renders the four columns, their counts, every card, status tokens and the archive drawer", async () => {
    render(<App />);

    // a named job's card carries the name, with the slug as its tooltip
    const draft = await screen.findByText("Stripe webhooks retry");
    expect(draft).toBeInTheDocument();
    expect(draft).toHaveAttribute("title", "stripe-webhooks");
    expect(screen.queryByText("stripe-webhooks")).toBeNull();

    const col = (name: string) => document.querySelector<HTMLElement>(`.col[data-col="${name}"]`)!;
    for (const name of ["draft", "working", "blocked", "done"]) {
      expect(col(name), name).not.toBeNull();
      expect(within(col(name)).getByText(name.toUpperCase())).toBeInTheDocument();
    }
    expect(within(col("draft")).getByText("2")).toBeInTheDocument();
    expect(within(col("working")).getByText("1")).toBeInTheDocument();
    expect(within(col("blocked")).getByText("1")).toBeInTheDocument();
    expect(within(col("done")).getByText("2")).toBeInTheDocument();

    for (const slug of ["flaky-ci", "search-reindex", "onboarding-copy", "rate-limits", "legacy-export"]) {
      expect(screen.getByText(slug)).toBeInTheDocument();
    }

    // status tokens
    expect(within(col("working")).getByText(/● working/)).toBeInTheDocument();
    expect(within(col("working")).getByText("⚙ bash")).toBeInTheDocument();
    expect(within(col("blocked")).getByText(/⚑ needs you/)).toBeInTheDocument();
    expect(within(col("done")).getAllByText(/✓ done/)).toHaveLength(2);
    expect(within(col("draft")).getAllByText("draft")).toHaveLength(2);

    // the notes mark, and the card's work: its tabs' issue and open PR (anchors that open in a new tab)
    expect(within(col("draft")).getByTitle("has notes")).toBeInTheDocument();
    const chip = within(col("working")).getByText("#482").closest("a");
    expect(chip).not.toBeNull();
    expect(chip).toHaveAttribute("target", "_blank");
    expect(chip).toHaveClass("kind-pr");
    expect(within(col("working")).getByText("#480").closest("a")).toHaveClass("kind-issue");

    // the archived job is in the drawer under DONE, not in a column
    const drawer = document.querySelector<HTMLElement>(".archive-drawer")!;
    expect(drawer).not.toBeNull();
    const head = within(drawer).getByRole("button", { name: /ARCHIVED/ });
    expect(head).toBeInTheDocument();
    expect(within(head).getByText("1")).toBeInTheDocument();
    expect(within(drawer).getByText("spike-graphql")).toBeInTheDocument();
    expect(within(col("done")).getAllByText(/✓ done/)).toHaveLength(2);

    // chrome: the daemon line and the Mac-shell hook element
    expect(document.querySelector("header.chrome")).not.toBeNull();
    expect(screen.getByText(/daemon pid 4242/)).toBeInTheDocument();
    expect(screen.getByText("6 jobs")).toBeInTheDocument();
  });

  it("⌘K opens the palette over the board or an open job; a pick opens that pane", async () => {
    render(<App />);
    const card = (await screen.findByText("flaky-ci")).closest(".card")!;
    const overlay = document.getElementById("job-overlay")!;
    expect(document.getElementById("palette")).toBeNull();

    fireEvent.keyDown(document, { key: "k", metaKey: true });
    const input = await screen.findByRole("combobox");
    expect(document.activeElement).toBe(input);
    // every pane, archived last, each with its status
    const options = screen.getAllByRole("option");
    expect(options.map((o) => o.querySelector(".pal-title")?.textContent)).toEqual([
      "Stripe webhooks retry",
      "flaky-ci",
      "search-reindex",
      "onboarding-copy",
      "rate-limits",
      "legacy-export",
      "spike-graphql",
    ]);
    expect(options[2]!.querySelector(".status")).toHaveTextContent("● working");
    expect(options[3]!.querySelector(".status")).toHaveTextContent("⚑ needs you");

    fireEvent.change(input, { target: { value: "reindex" } });
    expect(screen.getAllByRole("option")).toHaveLength(1);
    fireEvent.keyDown(input, { key: "Enter" });
    await waitFor(() => expect(overlay).not.toHaveAttribute("hidden"));
    expect(document.getElementById("palette")).toBeNull();
    expect(within(overlay).getByTitle("search-reindex")).toBeInTheDocument();

    // from an open job: ⌘K takes it, ctrl-K belongs to the pane; Escape
    // closes the palette and leaves the job open
    fireEvent.keyDown(document, { key: "k", ctrlKey: true });
    expect(document.getElementById("palette")).toBeNull();
    fireEvent.keyDown(document, { key: "k", metaKey: true });
    expect(screen.getByRole("combobox")).toBeInTheDocument();
    expect(overlay).not.toHaveAttribute("hidden");
    fireEvent.keyDown(document, { key: "Escape" });
    expect(document.getElementById("palette")).toBeNull();
    expect(overlay).not.toHaveAttribute("hidden");

    // the bar's button opens it too
    fireEvent.keyDown(document, { key: "Escape" });
    await waitFor(() => expect(overlay).toHaveAttribute("hidden"));
    fireEvent.click(screen.getByTitle(/jump to a pane/));
    expect(screen.getByRole("combobox")).toBeInTheDocument();
    // archived jobs are found too, marked as such
    fireEvent.change(screen.getByRole("combobox"), { target: { value: "graphql" } });
    expect(screen.getAllByRole("option")).toHaveLength(1);
    expect(screen.getByRole("option").querySelector(".pal-col")).toHaveTextContent("ARCHIVED");
    fireEvent.change(screen.getByRole("combobox"), { target: { value: "zzz" } });
    expect(screen.getByText(/nothing matches/)).toBeInTheDocument();
    expect(card).toBeInTheDocument();
  });

  it("⌘N opens the new job dialog, from the board or from an open job", async () => {
    render(<App />);
    const card = (await screen.findByText("flaky-ci")).closest(".card")!;
    const dialog = document.getElementById("new-job-overlay")!;
    const overlay = document.getElementById("job-overlay")!;
    expect(dialog).toHaveAttribute("hidden");

    fireEvent.keyDown(document, { key: "n", metaKey: true });
    expect(dialog).not.toHaveAttribute("hidden");
    await act(async () => {
      fireEvent.keyDown(document, { key: "Escape" });
    });
    expect(dialog).toHaveAttribute("hidden");

    fireEvent.click(card);
    await waitFor(() => expect(overlay).not.toHaveAttribute("hidden"));
    fireEvent.keyDown(document, { key: "n", ctrlKey: true });
    expect(dialog).toHaveAttribute("hidden");
    fireEvent.keyDown(document, { key: "n", metaKey: true });
    expect(overlay).toHaveAttribute("hidden");
    expect(dialog).not.toHaveAttribute("hidden");
  });

  it("opens the job overlay on a card click with the launch form, and Escape closes it", async () => {
    render(<App />);
    const card = (await screen.findByText("Stripe webhooks retry")).closest(".card")!;
    fireEvent.click(card);

    const overlay = document.getElementById("job-overlay")!;
    await waitFor(() => expect(overlay).not.toHaveAttribute("hidden"));
    // the head is called after the name; the slug sits beside it
    expect(within(overlay).getByTitle("stripe-webhooks")).toHaveTextContent("Stripe webhooks retry");
    expect(within(overlay).getByText("as stripe-webhooks")).toBeInTheDocument();
    expect(await within(overlay).findByLabelText(/DIRECTORY/)).toHaveValue("/Users/me/src/payments");
    expect(within(overlay).getByRole("button", { name: /START/ })).toBeInTheDocument();
    // no spec step: a job is briefed in its pane once pi is open
    expect(within(overlay).queryByLabelText(/SPEC/)).toBeNull();
    expect((within(overlay).getByPlaceholderText(/notes to self/) as HTMLTextAreaElement).value).toBe("check staging");
    // the sidebar shows the conversation; NOTES is a tab beside it
    expect(within(overlay).getByRole("tab", { name: /CONVERSATION/ })).toHaveAttribute("aria-selected", "true");
    expect(within(overlay).getByPlaceholderText(/notes to self/).closest(".side-panel")).toHaveAttribute("hidden");
    fireEvent.click(within(overlay).getByRole("tab", { name: /NOTES/ }));
    expect(within(overlay).getByPlaceholderText(/notes to self/).closest(".side-panel")).not.toHaveAttribute("hidden");
    expect(within(overlay).getByRole("tab", { name: /NOTES/ })).toHaveAttribute("aria-selected", "true");
    expect(overlay.querySelector(".convo-panel")).toHaveAttribute("hidden");
    // no links panel: a job's links are its tabs' work
    expect(within(overlay).queryByLabelText("link url")).toBeNull();
    expect(requests.some((r) => r.startsWith("GET /api/job/form?slug=stripe-webhooks"))).toBe(true);

    await act(async () => {
      fireEvent.keyDown(document, { key: "Escape" });
    });
    expect(overlay).toHaveAttribute("hidden");
  });

  it("opens a work chip without opening the card, and shows the tab in view's work in the overlay's head", async () => {
    render(<App />);
    fireEvent.click((await screen.findByText("#482")).closest("a")!);
    expect(document.getElementById("job-overlay")!).toHaveAttribute("hidden");
    expect(bodies).toEqual([]);

    fireEvent.click(screen.getByText("search-reindex").closest(".card")!);
    const overlay = document.getElementById("job-overlay")!;
    await waitFor(() => expect(overlay).not.toHaveAttribute("hidden"));
    const head = overlay.querySelector<HTMLElement>(".panel-head")!;
    expect(within(head).getByText("#480").closest("a")).toHaveAttribute("href", "https://github.com/acme/search/issues/480");
    expect(within(head).getByText("#482").closest("a")).toHaveAttribute("href", "https://github.com/acme/search/pull/482");
  });

  it("retries every pi in BLOCKED that failed or exited, threads too, from the BLOCKED head, and one from its overlay", async () => {
    const board = fixtureBoard();
    board.jobs.push(
      makeJob({ slug: "net-flake", state: "blocked", live: true, pi: { state: "idle", error: "Connection error.", ts: NOW - 50 }, retryable: true }),
      makeJob({ slug: "logged-out", state: "blocked", pi: { state: "exited", reason: "exited", ts: NOW - 900 }, retryable: true }),
      makeJob({
        slug: "threaded-flake",
        state: "blocked",
        live: true,
        pi: { state: "idle", reason: "idle", ts: NOW - 60 },
        threads: [
          { id: 0, name: "threaded-flake", live: true, pi: { state: "idle", reason: "idle", ts: NOW - 60 } },
          { id: 5, name: "CI", live: false, pi: { state: "exited", reason: "exited", ts: NOW - 900 }, retryable: true },
        ],
      }),
    );
    installFetch(board);
    render(<App />);
    const blocked = await waitFor(() => document.querySelector<HTMLElement>('.col[data-col="blocked"]')!);
    expect(await within(blocked).findByText("✗ Connection error")).toBeInTheDocument();
    fireEvent.click(within(blocked).getByRole("button", { name: "↻ retry 3" }));
    await waitFor(() => expect(bodies.filter((b) => b.path === "/api/retry").map((b) => b.slug).sort()).toEqual(["logged-out", "net-flake"]));
    await waitFor(() => expect(bodies.filter((b) => b.path === "/api/job/thread")).toEqual([{ path: "/api/job/thread", slug: "threaded-flake", op: "retry", id: 5 }]));

    fireEvent.click(within(blocked).getByText("net-flake").closest(".card")!);
    const overlay = document.getElementById("job-overlay")!;
    fireEvent.click(await within(overlay).findByRole("button", { name: /RETRY/ }));
    await waitFor(() => expect(bodies.filter((b) => b.path === "/api/retry")).toHaveLength(3));
    expect(bodies.at(-1)).toEqual({ path: "/api/retry", slug: "net-flake" });
  });

  it("⌘W closes the thread tab you are on, else whatever is open on top; never the board", async () => {
    const board = fixtureBoard();
    const NOW2 = Math.floor(Date.now() / 1000);
    board.jobs.push(
      makeJob({
        slug: "threaded",
        state: "working",
        live: true,
        pi: { state: "working", ts: NOW2 },
        threads: [
          { id: 0, name: "threaded", live: true, pi: { state: "working", ts: NOW2 } },
          { id: 5, name: "CI", live: true, pi: { state: "idle", reason: "idle", ts: NOW2 } },
        ],
      }),
    );
    installFetch(board);
    const confirm = vi.spyOn(window, "confirm");
    render(<App />);
    const overlay = document.getElementById("job-overlay")!;
    const closeKey = () => fireEvent.keyDown(document, { key: "w", metaKey: true });

    // nothing open: nothing happens
    await screen.findByText("threaded");
    closeKey();
    expect(overlay).toHaveAttribute("hidden");

    // the palette on top goes first
    fireEvent.keyDown(document, { key: "k", metaKey: true });
    expect(screen.getByRole("combobox")).toBeInTheDocument();
    closeKey();
    expect(screen.queryByRole("combobox")).toBeNull();

    // a job with one tab, on it: the overlay closes, the tab stays
    fireEvent.click(screen.getByText("flaky-ci").closest(".card")!);
    await waitFor(() => expect(overlay).not.toHaveAttribute("hidden"));
    closeKey();
    await waitFor(() => expect(overlay).toHaveAttribute("hidden"));
    expect(bodies.some((b) => b.path === "/api/job/thread")).toBe(false);

    // on a thread's tab: that thread is closed, no question asked; the overlay stays
    fireEvent.click(screen.getByText("threaded").closest(".card")!);
    await waitFor(() => expect(overlay).not.toHaveAttribute("hidden"));
    fireEvent.click(await within(overlay).findByRole("tab", { name: /CI/ }));
    closeKey();
    await waitFor(() => expect(bodies.filter((b) => b.path === "/api/job/thread")).toEqual([{ path: "/api/job/thread", slug: "threaded", op: "close", id: 5 }]));
    expect(confirm).not.toHaveBeenCalled();
    expect(overlay).not.toHaveAttribute("hidden");

    // on the first tab with another open: the first tab closes (the next
    // takes its place), the overlay stays
    fireEvent.click(within(overlay).getByRole("tab", { name: /^threaded/ }));
    closeKey();
    await waitFor(() => expect(bodies.filter((b) => b.path === "/api/job/thread")).toHaveLength(2));
    expect(bodies.at(-1)).toEqual({ path: "/api/job/thread", slug: "threaded", op: "close", id: 0 });
    expect(overlay).not.toHaveAttribute("hidden");
  });

  it("STOP in the overlay stops the tab in view, the first one as any other", async () => {
    render(<App />);
    fireEvent.click((await screen.findByText("search-reindex")).closest(".card")!);
    const overlay = document.getElementById("job-overlay")!;
    fireEvent.click(await within(overlay).findByRole("button", { name: /STOP/ }));
    await waitFor(() => expect(bodies.filter((b) => b.path === "/api/job/thread")).toEqual([{ path: "/api/job/thread", slug: "search-reindex", op: "stop", id: 3 }]));
    expect(bodies.some((b) => b.path === "/api/stop")).toBe(false);
  });

  it("remembers the tab you were on per job, and opens there next time", async () => {
    const board = fixtureBoard();
    const NOW2 = Math.floor(Date.now() / 1000);
    board.jobs.push(
      makeJob({
        slug: "threaded",
        state: "working",
        live: true,
        pi: { state: "working", ts: NOW2 },
        threads: [
          { id: 0, name: "threaded", live: true, pi: { state: "working", ts: NOW2 } },
          { id: 5, name: "CI", live: true, pi: { state: "idle", reason: "idle", ts: NOW2 } },
        ],
      }),
    );
    installFetch(board);
    render(<App />);
    const overlay = document.getElementById("job-overlay")!;
    fireEvent.click((await screen.findByText("threaded")).closest(".card")!);
    await waitFor(() => expect(overlay).not.toHaveAttribute("hidden"));
    fireEvent.click(await within(overlay).findByRole("tab", { name: /CI/ }));
    expect(within(overlay).getByRole("tab", { name: /CI/ })).toHaveAttribute("aria-selected", "true");
    await act(async () => {
      fireEvent.keyDown(document, { key: "Escape" });
    });
    await waitFor(() => expect(overlay).toHaveAttribute("hidden"));
    // another job opens on its own pi
    fireEvent.click(screen.getByText("flaky-ci").closest(".card")!);
    await waitFor(() => expect(overlay).not.toHaveAttribute("hidden"));
    await act(async () => {
      fireEvent.keyDown(document, { key: "Escape" });
    });
    await waitFor(() => expect(overlay).toHaveAttribute("hidden"));
    // back to the threaded job: on CI, where it was left
    fireEvent.click(screen.getByText("threaded").closest(".card")!);
    await waitFor(() => expect(overlay).not.toHaveAttribute("hidden"));
    await waitFor(() => expect(within(overlay).getByRole("tab", { name: /CI/ })).toHaveAttribute("aria-selected", "true"));
    expect(window.localStorage.getItem("driver.thread:threaded")).toBe("5");
  });

  it("⌘⇧V pastes the browser's front tab into the tab in view; ⚙ opens the settings", async () => {
    render(<App />);
    const overlay = document.getElementById("job-overlay")!;
    // nothing open: nothing pasted
    await screen.findByText("onboarding-copy");
    fireEvent.keyDown(document, { key: "V", code: "KeyV", metaKey: true, shiftKey: true });
    expect(requests.some((r) => r.includes("/api/context/browser"))).toBe(false);

    fireEvent.click(screen.getByText("onboarding-copy").closest(".card")!);
    await waitFor(() => expect(overlay).not.toHaveAttribute("hidden"));
    fireEvent.keyDown(document, { key: "V", code: "KeyV", metaKey: true, shiftKey: true });
    await waitFor(() => expect(bodies.filter((b) => b.path === "/api/job/paste")).toHaveLength(1));
    expect(bodies.at(-1)).toMatchObject({ path: "/api/job/paste", slug: "onboarding-copy", thread: 0, text: expect.stringContaining("https://x.io/p") });
    expect(await screen.findByText(/pasted “A page”/)).toBeInTheDocument();

    fireEvent.click(screen.getByTitle(/settings/i));
    const settings = document.getElementById("settings-overlay")!;
    await waitFor(() => expect(settings).not.toHaveAttribute("hidden"));
    expect(await within(settings).findByText("/Users/me/bin/driver")).toBeInTheDocument();
  });

  it("has no retry button when nothing blocked failed, and none in a job that waits on you", async () => {
    render(<App />);
    const blocked = await waitFor(() => document.querySelector<HTMLElement>('.col[data-col="blocked"]')!);
    await within(blocked).findByText("onboarding-copy");
    expect(within(blocked).queryByRole("button", { name: /retry/ })).toBeNull();
    fireEvent.click(within(blocked).getByText("onboarding-copy").closest(".card")!);
    const overlay = document.getElementById("job-overlay")!;
    await within(overlay).findByRole("button", { name: /STOP/ });
    expect(within(overlay).queryByRole("button", { name: /RETRY/ })).toBeNull();
  });

  it("⌘-click on a card opens its directory in the editor instead of the overlay", async () => {
    render(<App />);
    const card = (await screen.findByText("flaky-ci")).closest(".card")!;
    fireEvent.click(card, { metaKey: true });
    await waitFor(() => expect(requests).toContain("POST /api/job/open"));
    expect(document.getElementById("job-overlay")!).toHaveAttribute("hidden");
    expect(requests.some((r) => r.startsWith("GET /api/job/form"))).toBe(false);
  });

  it("autosaves the launch form once, 600ms after typing, under the optimistic lock", async () => {
    render(<App />);
    const card = (await screen.findByText("flaky-ci")).closest(".card")!;
    fireEvent.click(card);
    const overlay = document.getElementById("job-overlay")!;
    const model = (await within(overlay).findByLabelText(/MODEL/)) as HTMLInputElement;
    const before = requests.filter((r) => r.startsWith("POST /api/job/saveform")).length;
    expect(before).toBe(0);

    fireEvent.change(model, { target: { value: "anthropic/claude-" } });
    fireEvent.change(model, { target: { value: "anthropic/claude-sonnet-4-5" } });
    expect(within(overlay).getByText("…")).toBeInTheDocument();

    await waitFor(
      () => expect(requests.filter((r) => r.startsWith("POST /api/job/saveform"))).toHaveLength(1),
      { timeout: 2000 },
    );
    expect(await within(overlay).findByText("saved")).toBeInTheDocument();
    // re-renders after the save must not schedule another save
    await new Promise((r) => setTimeout(r, 900));
    expect(requests.filter((r) => r.startsWith("POST /api/job/saveform"))).toHaveLength(1);
    const dirLookups = requests.filter((r) => r.startsWith("GET /api/dirs")).length;
    expect(dirLookups).toBeGreaterThan(0);
    expect(dirLookups).toBeLessThanOrEqual(2);
  });

  it("rings a card that turned blocked unopened, and opening it posts seen once", async () => {
    render(<App />);
    const card = (await screen.findByText("onboarding-copy")).closest(".card")!;
    expect(card).toHaveClass("attention");
    expect(card).toHaveAttribute("title", "turned blocked since you last opened it");
    // only that one: the other cards, blocked or not, are plain
    expect(document.querySelectorAll(".card.attention")).toHaveLength(1);
    expect(requests.filter((r) => r === "POST /api/job/seen")).toHaveLength(0);

    fireEvent.click(card);
    await waitFor(() => expect(requests).toContain("POST /api/job/seen"));
    // the board is refetched after the write; one acknowledgement per ring
    await waitFor(() => expect(requests.filter((r) => r === "GET /api/board").length).toBeGreaterThan(1));
    expect(requests.filter((r) => r === "POST /api/job/seen")).toHaveLength(1);
  });

  it("rings a tab that stopped unseen, and its card while another tab works; looking at the tab posts seen for it", async () => {
    const board = fixtureBoard();
    const NOW2 = Math.floor(Date.now() / 1000);
    board.jobs.push(
      makeJob({
        slug: "threaded",
        state: "working",
        live: true,
        pi: { state: "working", ts: NOW2 },
        attention: true,
        threads: [
          { id: 0, name: "threaded", live: true, pi: { state: "working", ts: NOW2 } },
          { id: 5, name: "CI", live: true, pi: { state: "idle", reason: "idle", ts: NOW2 }, attention: true },
        ],
      }),
    );
    installFetch(board);
    render(<App />);
    const card = (await screen.findByText("threaded")).closest(".card")!;
    expect(card).toHaveClass("attention");
    expect(card).toHaveAttribute("title", "a thread stopped since you last looked at it");

    fireEvent.click(card);
    const overlay = document.getElementById("job-overlay")!;
    const ci = await within(overlay).findByRole("tab", { name: /CI/ });
    expect(ci).toHaveClass("attention");
    expect(within(overlay).getByRole("tab", { name: /^threaded/ })).not.toHaveClass("attention");
    // on the first tab, which has not stopped: nothing is acknowledged
    await new Promise((r) => setTimeout(r, 50));
    expect(bodies.filter((b) => b.path === "/api/job/seen")).toEqual([]);

    fireEvent.click(ci);
    await waitFor(() => expect(bodies.filter((b) => b.path === "/api/job/seen")).toEqual([{ path: "/api/job/seen", slug: "threaded", thread: 5 }]));
    await waitFor(() => expect(requests.filter((r) => r === "GET /api/board").length).toBeGreaterThan(1));
    expect(bodies.filter((b) => b.path === "/api/job/seen")).toHaveLength(1);
  });

  it("opening a card on its first tab acknowledges that tab, by its id", async () => {
    const board = fixtureBoard();
    const NOW2 = Math.floor(Date.now() / 1000);
    board.jobs.push(
      makeJob({
        slug: "threaded",
        state: "blocked",
        live: true,
        pi: { state: "idle", reason: "idle", ts: NOW2 },
        attention: true,
        threads: [
          { id: 3, name: "threaded", live: true, pi: { state: "idle", reason: "idle", ts: NOW2 }, attention: true },
          { id: 5, name: "CI", live: true, pi: { state: "idle", reason: "idle", ts: NOW2 } },
        ],
      }),
    );
    installFetch(board);
    render(<App />);
    fireEvent.click((await screen.findByText("threaded")).closest(".card")!);
    await waitFor(() => expect(bodies.filter((b) => b.path === "/api/job/seen")).toEqual([{ path: "/api/job/seen", slug: "threaded", thread: 3 }]));
  });

  it("shows a custom column after DONE with the cards parked in it, in their own state", async () => {
    const board = fixtureBoard();
    board.lanes = [{ id: 3, name: "later" }, { id: 5, name: "review" }];
    board.jobs.push(makeJob({ slug: "parked-fix", dir: "/Users/me/src/web", state: "working", lane: 3, live: true, pi: { state: "working", ts: NOW - 5 } }));
    installFetch(board);
    render(<App />);

    const lane = await findColumn("lane:3");
    const cols = [...document.querySelectorAll<HTMLElement>(".col[data-col]")].map((c) => c.dataset.col);
    expect(cols).toEqual(["draft", "working", "blocked", "done", "lane:3", "lane:5", "add"]);
    expect(within(lane).getByRole("button", { name: "later" })).toBeInTheDocument();
    expect(within(lane).getByText("1")).toBeInTheDocument();
    expect(within(lane).getByText("parked-fix")).toBeInTheDocument();
    expect(within(lane).getByText(/● working/)).toBeInTheDocument();
    const working = document.querySelector<HTMLElement>('.col[data-col="working"]')!;
    expect(within(working).queryByText("parked-fix")).toBeNull();
    expect(within(working).getByText("1")).toBeInTheDocument();
    expect(within(document.querySelector<HTMLElement>('.col[data-col="lane:5"]')!).getByText("0")).toBeInTheDocument();
    expect(screen.getByText("7 jobs")).toBeInTheDocument();
  });

  it("adds a column from the + at the end of the board", async () => {
    render(<App />);
    await screen.findByText("flaky-ci");
    expect(screen.queryByLabelText("new column name")).toBeNull();
    fireEvent.click(screen.getByRole("button", { name: "add a column" }));
    const input = screen.getByLabelText("new column name");
    expect(document.activeElement).toBe(input);
    fireEvent.keyDown(input, { key: "Escape" });
    expect(screen.queryByLabelText("new column name")).toBeNull();
    expect(bodies.filter((b) => b.path === "/api/lanes")).toHaveLength(0);

    fireEvent.click(screen.getByRole("button", { name: "add a column" }));
    const again = screen.getByLabelText("new column name");
    fireEvent.change(again, { target: { value: "  later  " } });
    fireEvent.keyDown(again, { key: "Enter" });
    await waitFor(() => expect(bodies).toContainEqual({ path: "/api/lanes", op: "add", name: "later" }));
    await waitFor(() => expect(screen.queryByLabelText("new column name")).toBeNull());
  });

  it("renames a column in place and removes it from its head", async () => {
    const board = fixtureBoard();
    board.lanes = [{ id: 3, name: "later" }];
    board.jobs.push(makeJob({ slug: "parked-fix", state: "done", lane: 3 }));
    installFetch(board);
    const confirm = vi.fn((_message?: string) => true);
    vi.stubGlobal("confirm", confirm);
    render(<App />);

    const lane = await findColumn("lane:3");
    fireEvent.click(within(lane).getByRole("button", { name: "later" }));
    const input = within(lane).getByLabelText("column name") as HTMLInputElement;
    expect(input.value).toBe("later");
    fireEvent.change(input, { target: { value: "in review" } });
    fireEvent.keyDown(input, { key: "Enter" });
    await waitFor(() => expect(bodies).toContainEqual({ path: "/api/lanes", op: "rename", id: 3, name: "in review" }));

    fireEvent.click(within(lane).getByRole("button", { name: "remove column later" }));
    expect(confirm).toHaveBeenCalledTimes(1);
    expect(String(confirm.mock.calls[0]?.[0])).toMatch(/1 card/);
    await waitFor(() => expect(bodies).toContainEqual({ path: "/api/lanes", op: "remove", id: 3 }));
  });

  it("lays the columns out in the board's order, lanes among the state columns, any it leaves out last", async () => {
    const board = fixtureBoard();
    board.lanes = [{ id: 3, name: "later" }, { id: 5, name: "review" }];
    board.columns = ["lane:3", "draft", "done", "lane:99", "watching", "working"];
    installFetch(board);
    render(<App />);
    await findColumn("lane:3");
    const cols = [...document.querySelectorAll<HTMLElement>(".col[data-col]")].map((c) => c.dataset.col);
    expect(cols).toEqual(["lane:3", "draft", "done", "working", "blocked", "lane:5", "add"]);
  });

  it("collapses a column to a strip that still shows its count, and remembers it", async () => {
    render(<App />);
    const working = await findColumn("working");
    await within(working).findByText("search-reindex");
    fireEvent.click(within(working).getByRole("button", { name: "collapse WORKING" }));
    expect(working).toHaveClass("collapsed");
    expect(within(working).queryByText("search-reindex")).toBeNull();
    const strip = within(working).getByRole("button", { name: "expand WORKING" });
    expect(strip).toHaveTextContent("WORKING");
    expect(strip).toHaveTextContent("1");
    expect(JSON.parse(localStorage.getItem("driver-collapsed-columns") ?? "[]")).toEqual(["working"]);

    cleanup();
    render(<App />);
    const again = await findColumn("working");
    expect(again).toHaveClass("collapsed");
    fireEvent.click(within(again).getByRole("button", { name: "expand WORKING" }));
    expect(again).not.toHaveClass("collapsed");
    expect(await within(again).findByText("search-reindex")).toBeInTheDocument();
    expect(localStorage.getItem("driver-collapsed-columns")).toBe("[]");
  });

  it.each([
    ["REVIEW", "/api/review"],
    ["WATCH", "/api/watch"],
  ])("has %s for a job with a pi up, and asks the tab in view", async (label, path) => {
    const board = fixtureBoard();
    const NOW2 = Math.floor(Date.now() / 1000);
    board.jobs.push(
      makeJob({
        slug: "threaded",
        state: "blocked",
        live: true,
        pi: { state: "idle", reason: "idle", ts: NOW2 },
        threads: [
          { id: 0, name: "threaded", live: true, pi: { state: "idle", reason: "idle", ts: NOW2 } },
          { id: 5, name: "CI", live: true, pi: { state: "idle", reason: "idle", ts: NOW2 } },
          { id: 7, name: "Docs", live: false, pi: { state: "exited", reason: "exited", ts: NOW2 } },
        ],
      }),
    );
    installFetch(board);
    render(<App />);
    const overlay = document.getElementById("job-overlay")!;
    const button = () => within(overlay).getByRole("button", { name: new RegExp(label) });

    fireEvent.click((await screen.findByText("threaded")).closest(".card")!);
    await within(overlay).findByRole("button", { name: new RegExp(label) });
    const buttons = within(overlay).getAllByRole("button").map((b) => b.textContent ?? "");
    const at = (name: RegExp) => buttons.findIndex((t) => name.test(t));
    expect([at(/REVIEW/), at(/WATCH/), at(/DONE/)]).toEqual([at(/STOP/) + 1, at(/STOP/) + 2, at(/STOP/) + 3]);
    fireEvent.click(button());
    await waitFor(() => expect(bodies).toContainEqual({ path, slug: "threaded", thread: 0 }));
    await waitFor(() => expect(button()).not.toBeDisabled());

    fireEvent.click(within(overlay).getByRole("tab", { name: /CI/ }));
    fireEvent.click(button());
    await waitFor(() => expect(bodies).toContainEqual({ path, slug: "threaded", thread: 5 }));
    await waitFor(() => expect(button()).not.toBeDisabled());

    // a tab whose pi is gone has nobody to ask
    fireEvent.click(within(overlay).getByRole("tab", { name: /Docs/ }));
    expect(button()).toBeDisabled();
    await act(async () => {
      fireEvent.keyDown(document, { key: "Escape" });
    });

    fireEvent.click((await screen.findByText("rate-limits")).closest(".card")!);
    await within(overlay).findByRole("button", { name: /REACTIVATE/ });
    expect(within(overlay).queryByRole("button", { name: new RegExp(label) })).toBeNull();
    await act(async () => {
      fireEvent.keyDown(document, { key: "Escape" });
    });

    fireEvent.click((await screen.findByText("flaky-ci")).closest(".card")!);
    await within(overlay).findByRole("button", { name: /START/ });
    expect(within(overlay).queryByRole("button", { name: new RegExp(label) })).toBeNull();
  });

  it.each([
    ["while the board is up", false],
    ["before the board is up", true],
  ])("opens the job on the tab a clicked notification names, asked by the shell %s", async (_when, early) => {
    const board = fixtureBoard();
    const NOW2 = Math.floor(Date.now() / 1000);
    board.jobs.push(
      makeJob({
        slug: "threaded",
        state: "blocked",
        live: true,
        pi: { state: "idle", reason: "idle", ts: NOW2 },
        threads: [
          { id: 0, name: "threaded", live: true, pi: { state: "idle", reason: "idle", ts: NOW2 } },
          { id: 5, name: "CI", live: true, pi: { state: "idle", reason: "idle", ts: NOW2 } },
        ],
      }),
    );
    installFetch(board);
    const ask = () => {
      window.driverPendingOpen = { slug: "threaded", thread: 5 };
      window.dispatchEvent(new CustomEvent("driver:open"));
    };
    if (early) ask();
    render(<App />);
    const overlay = document.getElementById("job-overlay")!;
    if (!early) {
      await screen.findByText("threaded");
      expect(overlay).toHaveAttribute("hidden");
      fireEvent.keyDown(document, { key: "k", metaKey: true });
      expect(screen.getByRole("combobox")).toBeInTheDocument();
      act(ask);
    }
    await waitFor(() => expect(overlay).not.toHaveAttribute("hidden"));
    await waitFor(() => expect(within(overlay).getByRole("tab", { name: /CI/ })).toHaveAttribute("aria-selected", "true"));
    expect(screen.queryByRole("combobox")).toBeNull();
    expect(window.driverPendingOpen).toBeUndefined();
  });

  it("has no WATCHING column, and nowhere to edit a watch prompt", async () => {
    render(<App />);
    await findColumn("done");
    expect(document.querySelector('.col[data-col="watching"]')).toBeNull();
    expect(screen.queryByRole("button", { name: "edit the watch prompt" })).toBeNull();
    expect(document.getElementById("watch-prompt-overlay")).toBeNull();
  });

  it("shows the session-ended banner for a finished job's terminal", async () => {
    render(<App />);
    const card = (await screen.findByText("rate-limits")).closest(".card")!;
    fireEvent.click(card);
    const overlay = document.getElementById("job-overlay")!;
    expect(await within(overlay).findByText(/session ended — reactivate to continue/)).toBeInTheDocument();
    expect(within(overlay).getByRole("button", { name: /REACTIVATE/ })).toBeInTheDocument();
    expect(within(overlay).getByRole("button", { name: /ARCHIVE/ })).toBeInTheDocument();
  });
});
