import { act, cleanup, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { App } from "../../App.tsx";
import type { WebBoard, WebCard, WebLane, WebProject } from "../../lib/types.ts";
import { makeBoard, makeCard, makeProject } from "../../test/fixtures.ts";

const NOW = Math.floor(Date.now() / 1000);

interface Server {
  projects: WebProject[];
  boards: Record<string, { threads: WebCard[]; lanes: WebLane[]; columns: string[] }>;
  closed: number;
}

const STATE_COLUMNS = ["draft", "working", "blocked", "done"];

function fixtureServer(): Server {
  return {
    closed: 0,
    projects: [
      makeProject({ slug: "search", name: "Search", dir: "/Users/me/src/search", color: "blue", has_notes: true, counts: { draft: 2, working: 1, blocked: 1, done: 2 }, attention: true }),
      makeProject({ slug: "payments", name: "Payments", label: "Externally Blocked", dir: "/Users/me/src/pay", model: "opus", counts: { draft: 0, working: 0, blocked: 2, done: 0 } }),
    ],
    boards: {
      search: {
        lanes: [],
        columns: STATE_COLUMNS,
        threads: [
          makeCard({ id: 1, name: "Stripe webhooks retry", state: "draft", color: "red" }),
          makeCard({ id: 2, name: "flaky ci", state: "draft" }),
          makeCard({
            id: 3,
            name: "reindex",
            state: "working",
            live: true,
            pi: { state: "working", tool: "bash", ts: NOW - 5 },
            issue: "https://github.com/acme/search/issues/480",
            prs: ["https://github.com/acme/search/pull/482"],
          }),
          makeCard({ id: 4, name: "onboarding copy", state: "blocked", live: true, pi: { state: "idle", ts: NOW - 100 }, attention: true }),
          makeCard({ id: 5, name: "rate limits", state: "done", finished_at: NOW - 86400 }),
          makeCard({ id: 6, name: "legacy export", state: "done", finished_at: NOW - 172800 }),
          makeCard({ id: 7, name: "spike graphql", state: "done", archived: true }),
        ],
      },
      payments: {
        lanes: [{ id: 9, name: "Parked" }],
        columns: [...STATE_COLUMNS, "lane:9"],
        threads: [
          makeCard({ id: 11, name: "refunds", state: "blocked", live: true, pi: { state: "idle", ts: NOW - 30 } }),
          makeCard({ id: 12, name: "ledger", state: "blocked", live: true, pi: { state: "idle", ts: NOW - 30 }, lane: 9 }),
        ],
      },
    },
  };
}

const json = (body: unknown, status = 200) =>
  new Response(JSON.stringify(body), { status, headers: { "content-type": "application/json" } });

const requests: string[] = [];
const bodies: Record<string, unknown>[] = [];
let server: Server;

function boardOf(asked: string): WebBoard {
  const project = server.boards[asked] ? asked : (server.projects[0]?.slug ?? "");
  const view = server.boards[project];
  return makeBoard({
    daemon: { pid: 4242, started_at: NOW - 3600, last_tick: NOW - 1, live: 2 },
    projects: server.projects,
    project,
    threads: view?.threads ?? [],
    lanes: view?.lanes ?? [],
    columns: view?.columns ?? STATE_COLUMNS,
    closed: server.closed,
  });
}

function installFetch(next: Server = fixtureServer()) {
  server = next;
  let made = 100;
  const fetchMock = vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
    const url = typeof input === "string" ? input : input instanceof URL ? input.href : input.url;
    const u = new URL(url, "http://localhost");
    requests.push(`${init?.method ?? "GET"} ${u.pathname}${u.search}`);
    const body = init?.body ? (JSON.parse(String(init.body)) as Record<string, unknown>) : {};
    if (init?.body) bodies.push({ path: u.pathname, ...body });
    switch (u.pathname) {
      case "/api/board":
        return json(boardOf(u.searchParams.get("project") ?? ""));
      case "/api/project": {
        if (body.op === "create") {
          const slug = `project-${server.projects.length + 1}`;
          server.projects = [...server.projects, makeProject({ slug, name: `project ${server.projects.length + 1}` })];
          server.boards[slug] = { threads: [], lanes: [], columns: STATE_COLUMNS };
          return json({ ok: true, slug });
        }
        if (body.op === "close") {
          server.projects = server.projects.filter((p) => p.slug !== body.slug);
          delete server.boards[String(body.slug)];
          server.closed++;
        }
        return json({ ok: true, slug: body.slug ?? "" });
      }
      case "/api/job/thread": {
        if (body.op !== "new" && body.op !== "fork") return json({ ok: true });
        const view = server.boards[String(body.slug)]!;
        const from = view.threads.find((c) => c.id === body.id);
        const card = makeCard({
          id: made++,
          name: String(body.name || `thread ${view.threads.length + 1}`),
          state: from ? "blocked" : "draft",
          live: true,
          pi: { state: from ? "idle" : "ready", ts: NOW },
          from: from?.id,
        });
        view.threads = [...view.threads, card];
        return json({ ok: true, thread: card });
      }
      case "/api/job/notes":
        return json(init?.method === "POST" ? { ok: true } : { text: u.searchParams.get("slug") === "search" ? "check staging" : "" });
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
const column = (name: string) => document.querySelector<HTMLElement>(`.col[data-col="${name}"]`)!;
const cardOf = async (name: string) => (await screen.findByText(name)).closest<HTMLElement>(".card")!;
const overlay = () => document.getElementById("job-overlay")!;
const tab = (name: RegExp) => screen.getByRole("tab", { name });
const posted = (path: string) => bodies.filter((b) => b.path === path);
const boardRequests = () => requests.filter((r) => r.startsWith("GET /api/board"));
const escape = () =>
  act(async () => {
    fireEvent.keyDown(document, { key: "Escape" });
  });

describe("BoardView (DOM smoke test)", () => {
  beforeEach(() => {
    requests.length = 0;
    bodies.length = 0;
    installFetch();
  });
  afterEach(() => {
    cleanup();
    vi.unstubAllGlobals();
    vi.restoreAllMocks();
    localStorage.clear();
    window.driverPendingOpen = undefined;
  });

  it("shows a tab per open project and the project in view's threads, one card each in its column, with its chips and ring", async () => {
    render(<App />);

    expect(await cardOf("Stripe webhooks retry")).toBeInTheDocument();
    const tabs = within(document.getElementById("project-tabs")!).getAllByRole("tab");
    expect(tabs.map((t) => t.querySelector(".project-name")?.textContent)).toEqual(["Search", "Payments"]);
    expect(tabs[0]).toHaveAttribute("aria-selected", "true");
    expect(tabs[0]).toHaveClass("attention");
    expect(tabs[0]!.querySelector(".project-count")).toHaveTextContent("1");
    expect(tabs[1]!.querySelector(".project-count")).toHaveTextContent("2");
    expect(tabs[1]!.querySelector(".project-label")).toHaveTextContent("Externally Blocked");
    expect(tabs[1]).not.toHaveClass("attention");

    for (const name of STATE_COLUMNS) {
      expect(column(name), name).not.toBeNull();
      expect(within(column(name)).getByText(name.toUpperCase())).toBeInTheDocument();
    }
    expect(within(column("draft")).getByText("2")).toBeInTheDocument();
    expect(within(column("working")).getByText("1")).toBeInTheDocument();
    expect(within(column("blocked")).getByText("1")).toBeInTheDocument();
    expect(within(column("done")).getByText("2")).toBeInTheDocument();
    expect(within(column("working")).getByText("reindex")).toBeInTheDocument();
    expect(within(column("blocked")).getByText("onboarding copy")).toBeInTheDocument();
    expect(within(column("done")).getByText("rate limits")).toBeInTheDocument();
    expect(screen.queryByText("refunds")).toBeNull();

    // status tokens
    expect(within(column("working")).getByText(/● working/)).toBeInTheDocument();
    expect(within(column("working")).getByText("⚙ bash")).toBeInTheDocument();
    expect(within(column("blocked")).getByText(/⚑ needs you/)).toBeInTheDocument();
    expect(within(column("done")).getAllByText(/✓ done/)).toHaveLength(2);
    expect(within(column("draft")).getAllByText("draft")).toHaveLength(2);

    // the card's work: its thread's issue and open PR (anchors that open in a new tab)
    const chip = within(column("working")).getByText("#482").closest("a");
    expect(chip).toHaveAttribute("target", "_blank");
    expect(chip).toHaveClass("kind-pr");
    expect(within(column("working")).getByText("#480").closest("a")).toHaveClass("kind-issue");

    // a card wears its own colour, else its project's; the one that stopped unseen wears a ring
    expect((await cardOf("Stripe webhooks retry")).style.getPropertyValue("--job-color")).toBe("var(--job-red)");
    expect((await cardOf("reindex")).style.getPropertyValue("--job-color")).toBe("var(--job-blue)");
    expect(await cardOf("onboarding copy")).toHaveClass("attention");
    expect(document.querySelectorAll(".card.attention")).toHaveLength(1);

    // the archived thread is in the drawer under DONE, not in a column
    const drawer = document.querySelector<HTMLElement>(".archive-drawer")!;
    const head = within(drawer).getByRole("button", { name: /ARCHIVED/ });
    expect(within(head).getByText("1")).toBeInTheDocument();
    expect(within(drawer).getByText("spike graphql")).toBeInTheDocument();

    // chrome: the daemon line and the Mac-shell hook element
    expect(document.querySelector("header.chrome")).not.toBeNull();
    expect(screen.getByText(/daemon pid 4242/)).toBeInTheDocument();
    expect(screen.getByText("6 threads")).toBeInTheDocument();
  });

  it("switches boards with the tabs: the board is requested for that project, and its cards and columns are its own", async () => {
    render(<App />);
    await cardOf("reindex");
    expect(document.querySelector('.col[data-col="lane:9"]')).toBeNull();

    fireEvent.click(tab(/Payments/));
    expect(await cardOf("refunds")).toBeInTheDocument();
    expect(requests).toContain("GET /api/board?project=payments");
    expect(tab(/Payments/)).toHaveAttribute("aria-selected", "true");
    expect(screen.queryByText("reindex")).toBeNull();
    const lane = await findColumn("lane:9");
    expect(within(lane).getByText("ledger")).toBeInTheDocument();
    expect(within(column("blocked")).queryByText("ledger")).toBeNull();
    expect(screen.getByText("2 threads")).toBeInTheDocument();
    expect(localStorage.getItem("driver.project")).toBe("payments");

    fireEvent.click(tab(/Search/));
    expect(await cardOf("reindex")).toBeInTheDocument();
    expect(document.querySelector('.col[data-col="lane:9"]')).toBeNull();

    // the project left in view is the one shown next time
    cleanup();
    localStorage.setItem("driver.project", "payments");
    requests.length = 0;
    render(<App />);
    expect(await cardOf("refunds")).toBeInTheDocument();
    expect(boardRequests()[0]).toBe("GET /api/board?project=payments");
  });

  it("⌘⇧] moves to the next project and ⌘⇧[ back, and the board is requested for it", async () => {
    render(<App />);
    await cardOf("reindex");
    fireEvent.keyDown(document, { code: "BracketRight", metaKey: true, shiftKey: true });
    expect(await cardOf("refunds")).toBeInTheDocument();
    expect(requests).toContain("GET /api/board?project=payments");
    fireEvent.keyDown(document, { code: "BracketLeft", metaKey: true, shiftKey: true });
    expect(await cardOf("reindex")).toBeInTheDocument();
  });

  it("⌘T posts a new project that copies the columns of the project in view, and shows it; + asks for a name and a folder", async () => {
    render(<App />);
    await cardOf("reindex");
    fireEvent.keyDown(document, { key: "t", metaKey: true });
    await waitFor(() => expect(posted("/api/project")).toEqual([{ path: "/api/project", op: "create", like: "search" }]));
    await waitFor(() => expect(tab(/project 3/)).toHaveAttribute("aria-selected", "true"));
    expect(requests).toContain("GET /api/board?project=project-3");
    expect(screen.queryByText("reindex")).toBeNull();
    expect(screen.getByText("0 threads")).toBeInTheDocument();

    fireEvent.click(screen.getByTitle(/new project/));
    const dialog = document.getElementById("new-project-overlay")!;
    expect(dialog).not.toHaveAttribute("hidden");
    expect(within(dialog).getByLabelText(/FOLDER/)).toHaveValue("/Users/me/src");
    fireEvent.change(within(dialog).getByLabelText(/NAME/), { target: { value: " ER Verifier " } });
    fireEvent.change(within(dialog).getByLabelText(/FOLDER/), { target: { value: "~/src/er" } });
    fireEvent.click(within(dialog).getByRole("button", { name: /CREATE/ }));
    await waitFor(() => expect(posted("/api/project").at(-1)).toEqual({ path: "/api/project", op: "create", name: "ER Verifier", dir: "~/src/er", model: "", like: "project-3" }));
    await waitFor(() => expect(dialog).toHaveAttribute("hidden"));
    await waitFor(() => expect(tab(/project 4/)).toHaveAttribute("aria-selected", "true"));
  });

  it("⌘W closes what is on top: the palette, a dialog, the open card; on a bare board the project in view, after asking when a thread works", async () => {
    const confirm = vi.spyOn(window, "confirm").mockReturnValue(false);
    render(<App />);
    const closeKey = () => fireEvent.keyDown(document, { key: "w", metaKey: true });
    await cardOf("reindex");

    // the palette on top goes first
    fireEvent.keyDown(document, { key: "k", metaKey: true });
    expect(screen.getByRole("combobox")).toBeInTheDocument();
    closeKey();
    expect(screen.queryByRole("combobox")).toBeNull();

    // then a dialog
    fireEvent.keyDown(document, { key: "n", metaKey: true });
    expect(document.getElementById("new-job-overlay")!).not.toHaveAttribute("hidden");
    closeKey();
    expect(document.getElementById("new-job-overlay")!).toHaveAttribute("hidden");

    // then the open card: its pi is left alone
    fireEvent.click(await cardOf("flaky ci"));
    await waitFor(() => expect(overlay()).not.toHaveAttribute("hidden"));
    closeKey();
    await waitFor(() => expect(overlay()).toHaveAttribute("hidden"));
    expect(bodies).toEqual([]);

    // a bare board: the project, which asks first while one of its threads works
    closeKey();
    expect(confirm).toHaveBeenCalledWith(expect.stringMatching(/Close Search\? 1 of its threads is working/));
    expect(posted("/api/project")).toEqual([]);
    confirm.mockReturnValue(true);
    closeKey();
    await waitFor(() => expect(posted("/api/project")).toEqual([{ path: "/api/project", op: "close", slug: "search" }]));
    expect(await cardOf("refunds")).toBeInTheDocument();
    expect(screen.queryByRole("tab", { name: /Search/ })).toBeNull();

    // none of Payments' threads works: no question
    confirm.mockClear();
    closeKey();
    await waitFor(() => expect(posted("/api/project")).toHaveLength(2));
    expect(confirm).not.toHaveBeenCalled();
  });

  it("⌘K opens the palette over the board or an open card: it finds a thread of the project in view, and another project by its name", async () => {
    render(<App />);
    const card = await cardOf("flaky ci");
    expect(document.getElementById("palette")).toBeNull();

    fireEvent.keyDown(document, { key: "k", metaKey: true });
    const input = await screen.findByRole("combobox");
    expect(document.activeElement).toBe(input);
    const options = screen.getAllByRole("option");
    expect(options.map((o) => o.querySelector(".pal-title")?.textContent)).toEqual([
      "Stripe webhooks retry",
      "flaky ci",
      "reindex",
      "onboarding copy",
      "rate limits",
      "legacy export",
      "spike graphql",
      "Payments",
    ]);
    expect(options[2]!.querySelector(".status")).toHaveTextContent("● working");
    expect(options[3]!.querySelector(".status")).toHaveTextContent("⚑ needs you");

    fireEvent.change(input, { target: { value: "reindex" } });
    expect(screen.getAllByRole("option")).toHaveLength(1);
    fireEvent.keyDown(input, { key: "Enter" });
    await waitFor(() => expect(overlay()).not.toHaveAttribute("hidden"));
    expect(document.getElementById("palette")).toBeNull();
    expect(within(overlay()).getByTitle("thread 3")).toHaveTextContent("reindex");

    // from an open card: ⌘K takes it, ctrl-K belongs to the pane; Escape
    // closes the palette and leaves the card open
    fireEvent.keyDown(document, { key: "k", ctrlKey: true });
    expect(document.getElementById("palette")).toBeNull();
    fireEvent.keyDown(document, { key: "k", metaKey: true });
    expect(screen.getByRole("combobox")).toBeInTheDocument();
    fireEvent.keyDown(document, { key: "Escape" });
    expect(document.getElementById("palette")).toBeNull();
    expect(overlay()).not.toHaveAttribute("hidden");

    // the bar's button opens it too; another project is found by its name
    await escape();
    await waitFor(() => expect(overlay()).toHaveAttribute("hidden"));
    fireEvent.click(screen.getByTitle(/jump to a pane/));
    fireEvent.change(screen.getByRole("combobox"), { target: { value: "graphql" } });
    expect(screen.getByRole("option").querySelector(".pal-col")).toHaveTextContent("ARCHIVED");
    fireEvent.change(screen.getByRole("combobox"), { target: { value: "paym" } });
    expect(screen.getAllByRole("option")).toHaveLength(1);
    fireEvent.keyDown(screen.getByRole("combobox"), { key: "Enter" });
    expect(await cardOf("refunds")).toBeInTheDocument();
    expect(tab(/Payments/)).toHaveAttribute("aria-selected", "true");
    expect(card).not.toBeInTheDocument();
  });

  it("⌘N opens NEW THREAD, from the board or from an open card; START posts a blank thread on the project in view and opens its card", async () => {
    render(<App />);
    const card = await cardOf("reindex");
    const dialog = document.getElementById("new-job-overlay")!;
    expect(dialog).toHaveAttribute("hidden");

    fireEvent.keyDown(document, { key: "n", metaKey: true });
    expect(dialog).not.toHaveAttribute("hidden");
    await escape();
    expect(dialog).toHaveAttribute("hidden");

    fireEvent.click(card);
    await waitFor(() => expect(overlay()).not.toHaveAttribute("hidden"));
    fireEvent.keyDown(document, { key: "n", ctrlKey: true });
    expect(dialog).toHaveAttribute("hidden");
    fireEvent.keyDown(document, { key: "n", metaKey: true });
    expect(dialog).not.toHaveAttribute("hidden");
    expect(within(dialog).getByText("in Search")).toBeInTheDocument();
    expect(within(dialog).queryByLabelText(/DIRECTORY|FOLDER/)).toBeNull();

    fireEvent.change(within(dialog).getByLabelText(/NAME/), { target: { value: " Topic E " } });
    fireEvent.change(within(dialog).getByLabelText(/MODEL/), { target: { value: "opus" } });
    fireEvent.click(within(dialog).getByRole("button", { name: /START/ }));
    await waitFor(() => expect(posted("/api/job/thread")).toEqual([{ path: "/api/job/thread", slug: "search", op: "new", name: "Topic E", model: "opus" }]));
    await waitFor(() => expect(dialog).toHaveAttribute("hidden"));
    await waitFor(() => expect(within(overlay()).getByTitle("thread 100")).toHaveTextContent("Topic E"));
    expect(within(column("draft")).getByText("Topic E")).toBeInTheDocument();

    // the button at the head of DRAFT opens it too
    await escape();
    fireEvent.click(screen.getByRole("button", { name: "+ NEW THREAD" }));
    expect(dialog).not.toHaveAttribute("hidden");
  });

  it("opens a card's overlay on a click: one thread, no tab row, its own actions and the project's notes; Escape closes it", async () => {
    render(<App />);
    fireEvent.click(await cardOf("reindex"));
    await waitFor(() => expect(overlay()).not.toHaveAttribute("hidden"));
    expect(within(overlay()).getByTitle("thread 3")).toHaveTextContent("reindex");
    expect(within(overlay()).getByText("in Search")).toBeInTheDocument();
    expect(within(overlay()).queryByRole("tablist", { name: "threads" })).toBeNull();
    expect(overlay().querySelector(".thread-tabs")).toBeNull();
    const buttons = within(overlay()).getAllByRole("button").map((b) => b.textContent ?? "");
    const at = (name: RegExp) => buttons.findIndex((t) => name.test(t));
    expect([at(/REVIEW/), at(/WATCH/), at(/DONE/), at(/CANCEL/)]).toEqual([at(/STOP/) + 1, at(/STOP/) + 2, at(/STOP/) + 3, at(/STOP/) + 4]);
    expect(within(overlay()).getByRole("button", { name: "⑂ fork" })).toBeInTheDocument();
    expect(within(overlay()).getByRole("button", { name: "✎ rename" })).toBeInTheDocument();

    // the sidebar shows the conversation; NOTES, the project's, is a tab beside it
    expect(within(overlay()).getByRole("tab", { name: /CONVERSATION/ })).toHaveAttribute("aria-selected", "true");
    const notes = (await within(overlay()).findByPlaceholderText(/notes to self/)) as HTMLTextAreaElement;
    expect(notes.value).toBe("check staging");
    expect(notes.closest(".side-panel")).toHaveAttribute("hidden");
    fireEvent.click(within(overlay()).getByRole("tab", { name: /NOTES/ }));
    expect(notes.closest(".side-panel")).not.toHaveAttribute("hidden");
    expect(overlay().querySelector(".convo-panel")).toHaveAttribute("hidden");
    expect(requests).toContain("GET /api/job/notes?slug=search");
    expect(requests).toContain("GET /api/job/conversation?slug=search&thread=3");

    await escape();
    expect(overlay()).toHaveAttribute("hidden");
  });

  it("shows the launch form for a thread that is not started, and saves its model once, 600ms after typing", async () => {
    render(<App />);
    fireEvent.click(await cardOf("flaky ci"));
    const model = (await within(overlay()).findByLabelText(/MODEL/)) as HTMLInputElement;
    expect(within(overlay()).getByRole("button", { name: /START/ })).toBeInTheDocument();
    expect(within(overlay()).queryByLabelText(/DIRECTORY|FOLDER|SPEC/)).toBeNull();
    expect(posted("/api/job/thread")).toHaveLength(0);

    fireEvent.change(model, { target: { value: "anthropic/claude-" } });
    fireEvent.change(model, { target: { value: "anthropic/claude-sonnet-4-5" } });
    expect(within(overlay()).getByText("…")).toBeInTheDocument();
    await waitFor(() => expect(posted("/api/job/thread")).toEqual([{ path: "/api/job/thread", slug: "search", op: "model", id: 2, model: "anthropic/claude-sonnet-4-5" }]), { timeout: 2000 });
    expect(await within(overlay()).findByText("saved")).toBeInTheDocument();
    // re-renders after the save must not schedule another save
    await new Promise((r) => setTimeout(r, 900));
    expect(posted("/api/job/thread")).toHaveLength(1);

    fireEvent.click(within(overlay()).getByRole("button", { name: /START/ }));
    await waitFor(() => expect(posted("/api/queue")).toEqual([{ path: "/api/queue", slug: "search", thread: 2 }]));
  });

  it("opens a work chip without opening the card, and shows the thread's work in the overlay's head", async () => {
    render(<App />);
    fireEvent.click((await screen.findByText("#482")).closest("a")!);
    expect(overlay()).toHaveAttribute("hidden");
    expect(bodies).toEqual([]);

    fireEvent.click(await cardOf("reindex"));
    await waitFor(() => expect(overlay()).not.toHaveAttribute("hidden"));
    const head = overlay().querySelector<HTMLElement>(".panel-head")!;
    expect(within(head).getByText("#480").closest("a")).toHaveAttribute("href", "https://github.com/acme/search/issues/480");
    expect(within(head).getByText("#482").closest("a")).toHaveAttribute("href", "https://github.com/acme/search/pull/482");
  });

  it("retries every pi in BLOCKED that failed or exited from the BLOCKED head, and one from its overlay", async () => {
    const next = fixtureServer();
    next.boards.search!.threads.push(
      makeCard({ id: 21, name: "net flake", state: "blocked", live: true, pi: { state: "idle", error: "Connection error.", ts: NOW - 50 }, retryable: true }),
      makeCard({ id: 22, name: "logged out", state: "blocked", pi: { state: "exited", reason: "exited", ts: NOW - 900 }, retryable: true }),
    );
    installFetch(next);
    render(<App />);
    const blocked = await findColumn("blocked");
    expect(await within(blocked).findByText("✗ Connection error")).toBeInTheDocument();
    fireEvent.click(within(blocked).getByRole("button", { name: "↻ retry 2" }));
    await waitFor(() => expect(posted("/api/retry").map((b) => b.thread).sort()).toEqual([21, 22]));
    expect(posted("/api/retry").every((b) => b.slug === "search")).toBe(true);

    fireEvent.click(within(blocked).getByText("net flake").closest(".card")!);
    fireEvent.click(await within(overlay()).findByRole("button", { name: /RETRY/ }));
    await waitFor(() => expect(posted("/api/retry")).toHaveLength(3));
    expect(bodies.at(-1)).toEqual({ path: "/api/retry", slug: "search", thread: 21 });
  });

  it("has no retry button when nothing blocked failed, and none on a thread that waits on you", async () => {
    render(<App />);
    const blocked = await findColumn("blocked");
    await within(blocked).findByText("onboarding copy");
    expect(within(blocked).queryByRole("button", { name: /retry/ })).toBeNull();
    fireEvent.click(within(blocked).getByText("onboarding copy").closest(".card")!);
    await within(overlay()).findByRole("button", { name: /STOP/ });
    expect(within(overlay()).queryByRole("button", { name: /RETRY/ })).toBeNull();
  });

  it.each([
    ["STOP", "/api/stop"],
    ["REVIEW", "/api/review"],
    ["WATCH", "/api/watch"],
    ["DONE", "/api/done"],
  ])("%s in the overlay acts on the open thread", async (label, path) => {
    render(<App />);
    fireEvent.click(await cardOf("reindex"));
    fireEvent.click(await within(overlay()).findByRole("button", { name: new RegExp(label) }));
    await waitFor(() => expect(posted(path)).toEqual([{ path, slug: "search", thread: 3 }]));
  });

  it("has REVIEW and WATCH only for a thread with a pi up", async () => {
    const next = fixtureServer();
    next.boards.search!.threads.push(makeCard({ id: 23, name: "gone", state: "blocked", live: false, pi: { state: "exited", reason: "exited", ts: NOW } }));
    installFetch(next);
    render(<App />);
    fireEvent.click(await cardOf("gone"));
    expect(await within(overlay()).findByRole("button", { name: /REVIEW/ })).toBeDisabled();
    expect(within(overlay()).getByRole("button", { name: /WATCH/ })).toBeDisabled();
    await escape();
    fireEvent.click(await cardOf("rate limits"));
    await within(overlay()).findByRole("button", { name: /REACTIVATE/ });
    expect(within(overlay()).queryByRole("button", { name: /REVIEW|WATCH/ })).toBeNull();
    await escape();
    fireEvent.click(await cardOf("flaky ci"));
    await within(overlay()).findByRole("button", { name: /START/ });
    expect(within(overlay()).queryByRole("button", { name: /REVIEW|WATCH/ })).toBeNull();
  });

  it("⌘D posts a fork of the open thread and opens the card it answers with; the fork box takes a name", async () => {
    render(<App />);
    await cardOf("reindex");
    fireEvent.keyDown(document, { key: "d", metaKey: true });
    expect(bodies).toEqual([]);

    fireEvent.click(await cardOf("reindex"));
    await waitFor(() => expect(overlay()).not.toHaveAttribute("hidden"));
    fireEvent.keyDown(document, { key: "d", ctrlKey: true });
    expect(bodies).toEqual([]);
    fireEvent.keyDown(document, { key: "d", metaKey: true });
    await waitFor(() => expect(posted("/api/job/thread")).toEqual([{ path: "/api/job/thread", slug: "search", op: "fork", id: 3, name: "" }]));
    await waitFor(() => expect(within(overlay()).getByTitle("thread 100")).toHaveTextContent("thread 8"));
    expect(await screen.findByText(/forked as thread 8/)).toBeInTheDocument();

    fireEvent.click(within(overlay()).getByRole("button", { name: "⑂ fork" }));
    const box = within(overlay()).getByPlaceholderText(/name of the fork/);
    fireEvent.change(box, { target: { value: "Topic E" } });
    fireEvent.keyDown(box, { key: "Enter" });
    await waitFor(() => expect(posted("/api/job/thread").at(-1)).toEqual({ path: "/api/job/thread", slug: "search", op: "fork", id: 100, name: "Topic E" }));
    await waitFor(() => expect(within(overlay()).getByTitle("thread 101")).toHaveTextContent("Topic E"));
  });

  it("⌘] opens the next card in board order and ⌘[ the previous, round the end", async () => {
    render(<App />);
    await cardOf("reindex");
    const next = () => fireEvent.keyDown(document, { code: "BracketRight", metaKey: true });
    const previous = () => fireEvent.keyDown(document, { code: "BracketLeft", metaKey: true });
    const shown = () => overlay().querySelector(".panel-title")?.textContent;

    next();
    await waitFor(() => expect(shown()).toBe("Stripe webhooks retry"));
    next();
    next();
    await waitFor(() => expect(shown()).toBe("reindex"));
    previous();
    await waitFor(() => expect(shown()).toBe("flaky ci"));
    previous();
    previous();
    await waitFor(() => expect(shown()).toBe("legacy export"));
    next();
    await waitFor(() => expect(shown()).toBe("Stripe webhooks retry"));
    fireEvent.keyDown(document, { code: "BracketRight", ctrlKey: true });
    expect(shown()).toBe("Stripe webhooks retry");
  });

  it("renames the open thread from the overlay's head", async () => {
    render(<App />);
    fireEvent.click(await cardOf("reindex"));
    fireEvent.click(await within(overlay()).findByRole("button", { name: "✎ rename" }));
    const box = within(overlay()).getByPlaceholderText("new name") as HTMLInputElement;
    expect(box.value).toBe("reindex");
    fireEvent.change(box, { target: { value: " Topic E " } });
    fireEvent.keyDown(box, { key: "Enter" });
    await waitFor(() => expect(posted("/api/job/thread")).toEqual([{ path: "/api/job/thread", slug: "search", op: "rename", id: 3, name: "Topic E" }]));
    await waitFor(() => expect(within(overlay()).queryByPlaceholderText("new name")).toBeNull());
  });

  it("remembers per project the card you left open, and shows it when you come back to its tab", async () => {
    render(<App />);
    fireEvent.click(await cardOf("reindex"));
    await waitFor(() => expect(overlay()).not.toHaveAttribute("hidden"));
    expect(localStorage.getItem("driver.card:search")).toBe("3");

    fireEvent.click(tab(/Payments/));
    await cardOf("refunds");
    expect(overlay()).toHaveAttribute("hidden");
    fireEvent.click(await cardOf("refunds"));
    await waitFor(() => expect(within(overlay()).getByTitle("thread 11")).toBeInTheDocument());

    fireEvent.click(tab(/Search/));
    await waitFor(() => expect(within(overlay()).getByTitle("thread 3")).toHaveTextContent("reindex"));
    await escape();
    expect(localStorage.getItem("driver.card:search")).toBeNull();
    fireEvent.click(tab(/Payments/));
    await waitFor(() => expect(within(overlay()).getByTitle("thread 11")).toHaveTextContent("refunds"));
  });

  it("⌘⇧V pastes the browser's front tab into the open card's pane; ⚙ opens the settings", async () => {
    render(<App />);
    // nothing open: nothing pasted
    await cardOf("onboarding copy");
    fireEvent.keyDown(document, { key: "V", code: "KeyV", metaKey: true, shiftKey: true });
    expect(requests.some((r) => r.includes("/api/context/browser"))).toBe(false);

    fireEvent.click(await cardOf("onboarding copy"));
    await waitFor(() => expect(overlay()).not.toHaveAttribute("hidden"));
    fireEvent.keyDown(document, { key: "V", code: "KeyV", metaKey: true, shiftKey: true });
    await waitFor(() => expect(posted("/api/job/paste")).toHaveLength(1));
    expect(bodies.at(-1)).toMatchObject({ path: "/api/job/paste", slug: "search", thread: 4, text: expect.stringContaining("https://x.io/p") });
    expect(await screen.findByText(/pasted “A page” into onboarding copy/)).toBeInTheDocument();

    fireEvent.click(screen.getByTitle(/settings/i));
    const settings = document.getElementById("settings-overlay")!;
    await waitFor(() => expect(settings).not.toHaveAttribute("hidden"));
    expect(await within(settings).findByText("/Users/me/bin/driver")).toBeInTheDocument();
  });

  it("⌘-click on a card opens its project's folder in the editor instead of the overlay", async () => {
    render(<App />);
    fireEvent.click(await cardOf("flaky ci"), { metaKey: true });
    await waitFor(() => expect(posted("/api/job/open")).toEqual([{ path: "/api/job/open", slug: "search" }]));
    expect(overlay()).toHaveAttribute("hidden");
  });

  it("rings a card that turned blocked unopened, and opening it posts seen once", async () => {
    render(<App />);
    const card = await cardOf("onboarding copy");
    expect(card).toHaveAttribute("title", "turned blocked since you last opened it");
    expect(posted("/api/job/seen")).toHaveLength(0);

    const before = boardRequests().length;
    fireEvent.click(card);
    await waitFor(() => expect(posted("/api/job/seen")).toEqual([{ path: "/api/job/seen", slug: "search", thread: 4 }]));
    // the board is refetched after the write; one acknowledgement per ring
    await waitFor(() => expect(boardRequests().length).toBeGreaterThan(before));
    expect(posted("/api/job/seen")).toHaveLength(1);
  });

  it("unarchives and deletes a thread from the drawer", async () => {
    vi.spyOn(window, "confirm").mockReturnValue(true);
    localStorage.setItem("driver-archive-open", "1");
    render(<App />);
    const archived = await cardOf("spike graphql");
    fireEvent.click(within(archived).getByRole("button", { name: /unarchive/ }));
    await waitFor(() => expect(posted("/api/unarchive")).toEqual([{ path: "/api/unarchive", slug: "search", thread: 7 }]));
    fireEvent.click(within(archived).getByRole("button", { name: /delete forever/ }));
    await waitFor(() => expect(posted("/api/delete")).toEqual([{ path: "/api/delete", slug: "search", thread: 7 }]));
  });

  it("adds a column to the project in view from the + at the end of the board; it is not shown on another project", async () => {
    render(<App />);
    await cardOf("flaky ci");
    expect(screen.queryByLabelText("new column name")).toBeNull();
    fireEvent.click(screen.getByRole("button", { name: "add a column" }));
    const input = screen.getByLabelText("new column name");
    expect(document.activeElement).toBe(input);
    fireEvent.keyDown(input, { key: "Escape" });
    expect(screen.queryByLabelText("new column name")).toBeNull();
    expect(posted("/api/lanes")).toHaveLength(0);

    server.boards.search!.lanes = [{ id: 3, name: "later" }];
    fireEvent.click(screen.getByRole("button", { name: "add a column" }));
    const again = screen.getByLabelText("new column name");
    fireEvent.change(again, { target: { value: "  later  " } });
    fireEvent.keyDown(again, { key: "Enter" });
    await waitFor(() => expect(bodies).toContainEqual({ path: "/api/lanes", slug: "search", op: "add", name: "later" }));
    expect(await findColumn("lane:3")).toBeInTheDocument();

    fireEvent.click(tab(/Payments/));
    await cardOf("refunds");
    expect(document.querySelector('.col[data-col="lane:3"]')).toBeNull();
    expect(column("lane:9")).not.toBeNull();
  });

  it("renames a column in place and removes it from its head, on the project in view", async () => {
    const confirm = vi.spyOn(window, "confirm").mockReturnValue(true);
    render(<App />);
    await cardOf("reindex");
    fireEvent.click(tab(/Payments/));
    const lane = await findColumn("lane:9");
    expect(within(lane).getByText(/⚑ needs you/)).toBeInTheDocument();
    fireEvent.click(within(lane).getByRole("button", { name: "Parked" }));
    const input = within(lane).getByLabelText("column name") as HTMLInputElement;
    expect(input.value).toBe("Parked");
    fireEvent.change(input, { target: { value: "in review" } });
    fireEvent.keyDown(input, { key: "Enter" });
    await waitFor(() => expect(bodies).toContainEqual({ path: "/api/lanes", slug: "payments", op: "rename", id: 9, name: "in review" }));

    fireEvent.click(within(lane).getByRole("button", { name: "remove column Parked" }));
    expect(confirm).toHaveBeenCalledTimes(1);
    expect(String(confirm.mock.calls[0]?.[0])).toMatch(/1 card/);
    await waitFor(() => expect(bodies).toContainEqual({ path: "/api/lanes", slug: "payments", op: "remove", id: 9 }));
  });

  it("lays the columns out in the project's order, lanes among the state columns, any it leaves out last", async () => {
    const next = fixtureServer();
    next.boards.search!.lanes = [{ id: 3, name: "later" }, { id: 5, name: "review" }];
    next.boards.search!.columns = ["lane:3", "draft", "done", "lane:99", "watching", "working"];
    installFetch(next);
    render(<App />);
    await findColumn("lane:3");
    const cols = [...document.querySelectorAll<HTMLElement>(".col[data-col]")].map((c) => c.dataset.col);
    expect(cols).toEqual(["lane:3", "draft", "done", "working", "blocked", "lane:5", "add"]);
    expect(document.querySelector('.col[data-col="watching"]')).toBeNull();
  });

  it("collapses a column to a strip that still shows its count, and remembers it for that project", async () => {
    render(<App />);
    const working = await findColumn("working");
    await within(working).findByText("reindex");
    fireEvent.click(within(working).getByRole("button", { name: "collapse WORKING" }));
    expect(working).toHaveClass("collapsed");
    expect(within(working).queryByText("reindex")).toBeNull();
    const strip = within(working).getByRole("button", { name: "expand WORKING" });
    expect(strip).toHaveTextContent("WORKING");
    expect(strip).toHaveTextContent("1");
    expect(JSON.parse(localStorage.getItem("driver-collapsed-columns:search") ?? "[]")).toEqual(["working"]);

    fireEvent.click(tab(/Payments/));
    await cardOf("refunds");
    expect(column("working")).not.toHaveClass("collapsed");

    cleanup();
    localStorage.setItem("driver.project", "search");
    render(<App />);
    const again = await findColumn("working");
    await waitFor(() => expect(again).toHaveClass("collapsed"));
    fireEvent.click(within(again).getByRole("button", { name: "expand WORKING" }));
    expect(again).not.toHaveClass("collapsed");
    expect(await within(again).findByText("reindex")).toBeInTheDocument();
    expect(localStorage.getItem("driver-collapsed-columns:search")).toBe("[]");
  });

  it.each([
    ["in the project in view, while the board is up", "search", 4, "onboarding copy", false],
    ["in another project", "payments", 11, "refunds", false],
    ["before the board is up", "payments", 11, "refunds", true],
  ])("opens the card a clicked notification names, %s", async (_when, slug, thread, name, early) => {
    const ask = () => {
      window.driverPendingOpen = { slug, thread };
      window.dispatchEvent(new CustomEvent("driver:open"));
    };
    if (early) ask();
    render(<App />);
    if (!early) {
      await cardOf("reindex");
      expect(overlay()).toHaveAttribute("hidden");
      fireEvent.keyDown(document, { key: "k", metaKey: true });
      expect(screen.getByRole("combobox")).toBeInTheDocument();
      act(ask);
    }
    await waitFor(() => expect(overlay()).not.toHaveAttribute("hidden"));
    await waitFor(() => expect(within(overlay()).getByTitle(`thread ${thread}`)).toHaveTextContent(name));
    expect(screen.queryByRole("combobox")).toBeNull();
    expect(window.driverPendingOpen).toBeUndefined();
    expect(screen.getByRole("tab", { selected: true, name: slug === "search" ? /Search/ : /Payments/ })).toBeInTheDocument();
  });

  it("shows the session-ended banner for a finished thread's terminal", async () => {
    render(<App />);
    fireEvent.click(await cardOf("rate limits"));
    expect(await within(overlay()).findByText(/session ended — reactivate to continue/)).toBeInTheDocument();
    expect(within(overlay()).getByRole("button", { name: /REACTIVATE/ })).toBeInTheDocument();
    expect(within(overlay()).getByRole("button", { name: /ARCHIVE/ })).toBeInTheDocument();
  });

  it("says so when no project is open", async () => {
    installFetch({ projects: [], boards: {}, closed: 0 });
    render(<App />);
    expect(await screen.findByText(/No project is open/)).toBeInTheDocument();
    expect(document.querySelector(".col")).toBeNull();
  });
});
