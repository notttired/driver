import type { CSSProperties } from "react";

import { age, cardColorVar } from "../../lib/format.ts";
import { cardKey } from "../../lib/jobKey.ts";
import type { WebCard } from "../../lib/types.ts";
import { useProject } from "../../hooks/useProject.ts";
import type { BoardActions } from "./BoardView.tsx";

export function ArchivedCard({ card, actions }: { card: WebCard; actions: BoardActions }) {
  const key = cardKey(card);
  const jc = cardColorVar(card, useProject());
  const style = {
    "--state": "var(--text-2)",
    ...(jc ? { "--job-color": jc } : {}),
  } as CSSProperties;
  return (
    <div
      className="card archived"
      style={style}
      data-thread={card.id}
      data-editable="false"
      onClick={() => {
        if (window.getSelection()?.toString()) return;
        actions.onOpenJob(key);
      }}
    >
      <div className="card-top">
        <span className="slug">{card.name}</span>
        <span className="state">■ archived</span>
      </div>
      <div className="meta">
        <span className="age" data-age>
          {age(card.finished_at || card.mtime)}
        </span>
      </div>
      <div className="card-actions">
        <button
          className="btn unarchive"
          data-no-drag
          onClick={(e) => {
            e.stopPropagation();
            actions.onUnarchive(card);
          }}
        >
          ⬆ unarchive
        </button>
        <button
          className="btn delete"
          data-no-drag
          onClick={(e) => {
            e.stopPropagation();
            if (window.confirm(`Delete ${card.name} forever? This removes its conversation.`)) {
              actions.onDeleteForever(card);
            }
          }}
        >
          ✕ delete forever
        </button>
      </div>
    </div>
  );
}
