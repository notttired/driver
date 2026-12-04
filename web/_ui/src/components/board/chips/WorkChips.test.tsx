import { cleanup, fireEvent, render, screen } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";

import { WorkChips, workOf } from "./WorkChips.tsx";

describe("workOf", () => {
  it("is a card's issue and its open PRs", () => {
    expect(workOf({ issue: "https://github.com/o/r/issues/7", prs: ["https://github.com/o/r/pull/12"] })).toEqual({
      issues: ["https://github.com/o/r/issues/7"],
      prs: ["https://github.com/o/r/pull/12"],
    });
    expect(workOf({ prs: ["https://x.io/pull/1"] })).toEqual({ issues: [], prs: ["https://x.io/pull/1"] });
    expect(workOf(undefined)).toEqual({ issues: [], prs: [] });
  });
});

describe("WorkChips", () => {
  afterEach(cleanup);

  it("shows an issue as its number or its host and a PR as its number, each a link that leaves the card shut", () => {
    const onCard = vi.fn();
    render(
      <div onClick={onCard}>
        <WorkChips work={{ issues: ["https://torrent.shopify.io/issues/PG-15", "https://github.com/o/r/issues/7"], prs: ["https://delta.shopify.io/shop/world/pull/2498984"] }} />
      </div>,
    );
    const torrent = screen.getByText("torrent.shopify.io").closest("a")!;
    expect(torrent).toHaveAttribute("href", "https://torrent.shopify.io/issues/PG-15");
    expect(torrent).toHaveAttribute("target", "_blank");
    expect(torrent).toHaveAttribute("title", "issue · https://torrent.shopify.io/issues/PG-15");
    expect(screen.getByText("#7").closest("a")).toHaveClass("kind-issue");
    const pr = screen.getByText("#2498984").closest("a")!;
    expect(pr).toHaveClass("kind-pr");
    expect(pr).toHaveAttribute("title", "open PR · https://delta.shopify.io/shop/world/pull/2498984");
    fireEvent.click(pr);
    expect(onCard).not.toHaveBeenCalled();
  });

  it("shows nothing when there is no work", () => {
    const { container } = render(<WorkChips work={{ issues: [], prs: [] }} />);
    expect(container).toBeEmptyDOMElement();
  });
});
