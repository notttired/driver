import { useState } from "react";

import type { WebJob } from "../../lib/types.ts";

export interface RetryTarget {
  slug: string;
  thread: number;
  name: string;
}

export function RetryAll({ jobs, onRetry }: { jobs: WebJob[]; onRetry: (targets: RetryTarget[]) => Promise<void> }) {
  const [busy, setBusy] = useState(false);
  const targets = jobs.flatMap((j) =>
    (j.threads ?? [{ id: 0, name: j.name || j.slug, live: j.live, retryable: j.retryable }])
      .filter((t) => t.retryable)
      .map((t) => ({ slug: j.slug, thread: t.id, name: t.id ? `${j.slug} · ${t.name}` : j.slug })),
  );
  if (!targets.length) return null;
  return (
    <button
      className="btn ghost col-retry"
      id="retry-all"
      disabled={busy}
      title="start again every pi here, in any tab, that exited or gave up on its last turn"
      onClick={() => {
        setBusy(true);
        void onRetry(targets).finally(() => setBusy(false));
      }}
    >
      ↻ retry {targets.length}
    </button>
  );
}
