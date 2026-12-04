import { useState } from "react";

import type { WebCard } from "../../lib/types.ts";

export function RetryAll({ jobs, onRetry }: { jobs: WebCard[]; onRetry: (targets: WebCard[]) => Promise<void> }) {
  const [busy, setBusy] = useState(false);
  const targets = jobs.filter((c) => c.retryable);
  if (!targets.length) return null;
  return (
    <button
      className="btn ghost col-retry"
      id="retry-all"
      disabled={busy}
      title="start again every pi here that exited or gave up on its last turn"
      onClick={() => {
        setBusy(true);
        void onRetry(targets).finally(() => setBusy(false));
      }}
    >
      ↻ retry {targets.length}
    </button>
  );
}
