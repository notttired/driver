import { isHttpUrl, workLabel } from "../../../lib/links.ts";
import type { WebThread } from "../../../lib/types.ts";

export interface Work {
  issues: string[];
  prs: string[];
}

export function tabWork(t: WebThread | undefined): Work {
  return { issues: t?.issue ? [t.issue] : [], prs: t?.prs ?? [] };
}

export function workOf(tabs: readonly WebThread[] | undefined): Work {
  const issues = new Set<string>();
  const prs = new Set<string>();
  for (const t of tabs ?? []) {
    if (t.issue) issues.add(t.issue);
    for (const p of t.prs ?? []) prs.add(p);
  }
  return { issues: [...issues], prs: [...prs] };
}

export function WorkChips({ work }: { work: Work }) {
  if (!work.issues.length && !work.prs.length) return null;
  return (
    <div className="prs">
      {work.issues.map((u) => (
        <WorkChip key={u} url={u} kind="issue" />
      ))}
      {work.prs.map((u) => (
        <WorkChip key={u} url={u} kind="pr" />
      ))}
    </div>
  );
}

function WorkChip({ url, kind }: { url: string; kind: "issue" | "pr" }) {
  const cls = `pr-chip kind-${kind}`;
  const title = `${kind === "issue" ? "issue" : "open PR"} · ${url}`;
  const body = (
    <>
      {kind === "issue" ? <span className="kind-glyph">◇</span> : null}
      {workLabel(url)}
    </>
  );
  if (!isHttpUrl(url)) {
    return (
      <span className={cls} title={title}>
        {body}
      </span>
    );
  }
  return (
    <a className={cls} href={url} target="_blank" rel="noreferrer" title={title} data-no-drag onClick={(e) => e.stopPropagation()}>
      {body}
    </a>
  );
}
