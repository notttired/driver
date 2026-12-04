import type { CSSProperties, MouseEvent } from "react";

import { age, cardColorVar, columnFor } from "../../lib/format.ts";
import { cardKey } from "../../lib/jobKey.ts";
import { statusToken } from "../../lib/status.ts";
import type { WebCard } from "../../lib/types.ts";
import { useProject } from "../../hooks/useProject.ts";
import type { BoardActions } from "./BoardView.tsx";
import { useCardSubmitting, useSortableCard, type SortableCard } from "./DragProvider.tsx";
import { WorkChips, workOf } from "./chips/WorkChips.tsx";

export interface JobCardProps {
  card: WebCard;
  actions: BoardActions;
}

/** A board card: sortable, clickable, drawn with its colour on the left edge. */
export function JobCard({ card, actions }: JobCardProps) {
  const key = cardKey(card);
  const drag = useSortableCard(key);
  const submitting = useCardSubmitting(key);
  return (
    <JobCardView
      card={card}
      drag={drag}
      submitting={submitting}
      onOpen={(e) => {
        // a click that ends a text selection is not a click on the card
        if (window.getSelection()?.toString()) return;
        // ⌘-click: the project's folder in the editor, not the overlay
        if (e.metaKey) {
          actions.onOpenDir();
          return;
        }
        // a card mid-submit is about to change state; let it land first
        if (submitting) return;
        actions.onOpenJob(key);
      }}
    />
  );
}

/** The DragOverlay's copy: same markup, no sortable registration. */
export function GhostJobCard({ card }: { card: WebCard }) {
  const submitting = useCardSubmitting(cardKey(card));
  return <JobCardView card={card} submitting={submitting} ghost />;
}

interface JobCardViewProps {
  card: WebCard;
  submitting: boolean;
  drag?: SortableCard;
  ghost?: boolean;
  onOpen?: (e: MouseEvent<HTMLDivElement>) => void;
}

function JobCardView({ card, submitting, drag, ghost, onOpen }: JobCardViewProps) {
  const project = useProject();
  const col = columnFor(card.state);
  const jc = cardColorVar(card, project);
  const tok = statusToken(card);
  const model = card.model || project?.model;

  const style = {
    ...(jc ? { "--job-color": jc } : {}),
    ...(drag?.style ?? {}),
  } as CSSProperties;

  return (
    <div
      ref={drag?.setNodeRef}
      className={
        "card editable" +
        (drag?.className ? " " + drag.className : "") +
        (submitting ? " submitting" : "") +
        (card.attention ? " attention" : "") +
        (ghost ? " dragging-overlay" : "")
      }
      style={style}
      title={card.attention ? "turned blocked since you last opened it" : undefined}
      data-thread={card.id}
      data-col={col}
      onClick={onOpen}
      {...(drag?.attributes ?? {})}
      {...(drag?.listeners ?? {})}
    >
      <div className="card-top">
        {submitting ? <span className="submit-spinner" aria-hidden="true" /> : null}
        <span className="slug" title={project ? `${project.dir}\n⌘-click the card: open in editor` : undefined}>
          {card.name}
        </span>
      </div>
      <div className="meta">
        <span className="age" data-age title={model ? `model ${model}` : undefined}>
          {age(card.mtime)}
        </span>
        <span className={`status status-${col} status-${tok.variant}`} title={tok.title ?? tok.detail}>
          {tok.text}
          {tok.detail ? <i className="tool">{tok.detail}</i> : null}
        </span>
      </div>
      {submitting ? (
        <div className="submitting-line">starting session… (request in flight)</div>
      ) : null}
      <WorkChips work={workOf(card)} />
    </div>
  );
}
