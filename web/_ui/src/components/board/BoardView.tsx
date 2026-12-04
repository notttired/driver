import type { BoardModel } from "../../hooks/useBoard.ts";
import { useCollapsedColumns } from "../../hooks/useCollapsedColumns.ts";
import { isStateColumn, laneId } from "../../lib/columns.ts";
import { cardKey } from "../../lib/jobKey.ts";
import type { WebCard } from "../../lib/types.ts";
import { ArchiveDrawer } from "./ArchiveDrawer.tsx";
import { BoardBar } from "./BoardBar.tsx";
import { BoardColumn } from "./Column.tsx";
import { SortableColumns, useColumns } from "./DragProvider.tsx";
import { JobCard } from "./JobCard.tsx";
import { AddLane, LaneRemove, LaneTitle } from "./LaneControls.tsx";
import { RetryAll } from "./RetryAll.tsx";

/** What a card can ask the app to do. Every write goes through the app's
 *  mutate so the board refreshes the same way whatever triggered it. */
export interface BoardActions {
  /** open the card's overlay for a board key (cardKey()) */
  onOpenJob(key: string): void;
  /** ⌘-click: open the project's folder in the editor (no overlay) */
  onOpenDir(): void;
  onRetry(targets: WebCard[]): Promise<void>;
  /** open the new-thread dialog */
  onNewJob(): void;
  onUnarchive(card: WebCard): void;
  onDeleteForever(card: WebCard): void;
  /** a column of your own */
  onAddLane(name: string): void;
  onRenameLane(id: number, name: string): void;
  onRemoveLane(id: number): void;
}

export interface BoardViewProps {
  board: BoardModel;
  actions: BoardActions;
  /** open the ⌘K palette */
  onSearch: () => void;
}

export function BoardView({ board, actions, onSearch }: BoardViewProps) {
  const { byColumn, archived } = board;
  const columns = useColumns();
  const { isCollapsed, toggle } = useCollapsedColumns(board.slug);
  const renderCard = (c: WebCard) => <JobCard key={cardKey(c)} card={c} actions={actions} />;
  if (board.board && !board.project) {
    return (
      <main className="board board-empty" id="board">
        <p className="empty-board">No project is open. Press + above, or ⌘T, to make one.</p>
      </main>
    );
  }
  return (
    <>
      <BoardBar total={(board.board?.threads ?? []).filter((c) => !c.archived).length} onSearch={onSearch} />
      <main className="board" id="board">
        <SortableColumns columns={columns}>
          {columns.map((col) => {
            const all = byColumn[col] ?? [];
            const shared = {
              col,
              jobs: all,
              onNewJob: actions.onNewJob,
              renderCard,
              collapsed: isCollapsed(col),
              onToggleCollapse: () => toggle(col),
            };
            if (isStateColumn(col)) {
              return (
                <BoardColumn
                  key={col}
                  {...shared}
                  label={col.toUpperCase()}
                  head={col === "blocked" ? <RetryAll jobs={byColumn.blocked} onRetry={actions.onRetry} /> : undefined}
                  footer={col === "done" ? <ArchiveDrawer archived={archived} actions={actions} /> : undefined}
                />
              );
            }
            const lane = board.lanes.find((l) => l.id === laneId(col));
            if (!lane) return null;
            return (
              <BoardColumn
                key={col}
                {...shared}
                label={lane.name}
                title={<LaneTitle lane={lane} onRename={actions.onRenameLane} />}
                head={<LaneRemove lane={lane} count={all.length} onRemove={actions.onRemoveLane} />}
              />
            );
          })}
        </SortableColumns>
        <AddLane onAdd={actions.onAddLane} />
      </main>
    </>
  );
}
