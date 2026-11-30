import { afterEach, describe, expect, it, vi } from "vitest";

import { activatePaneLink } from "./TerminalPane.tsx";

describe("activatePaneLink", () => {
  afterEach(() => vi.restoreAllMocks());

  it("opens a pane URL on ⌘-click, and leaves a plain click alone", () => {
    const open = vi.spyOn(window, "open").mockImplementation(() => null);
    activatePaneLink({ metaKey: false, ctrlKey: false }, "https://x.io/a");
    expect(open).not.toHaveBeenCalled();

    activatePaneLink({ metaKey: true, ctrlKey: false }, "https://x.io/a");
    expect(open).toHaveBeenCalledWith("https://x.io/a", "_blank", "noopener,noreferrer");
  });
});
