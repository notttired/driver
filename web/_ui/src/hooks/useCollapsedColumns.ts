import { useCallback, useEffect, useState } from "react";

import type { Column } from "../lib/columns.ts";
import { readLS, writeLS } from "./useLocalStorage.ts";

export const COLLAPSED_KEY = "driver-collapsed-columns";

const keyOf = (project: string) => `${COLLAPSED_KEY}:${project}`;

function read(project: string): Column[] {
  try {
    const parsed: unknown = JSON.parse(readLS(keyOf(project)) ?? "[]");
    return Array.isArray(parsed) ? parsed.filter((c): c is Column => typeof c === "string") : [];
  } catch {
    return [];
  }
}

/** Which columns of a project are folded to a strip — a view choice this browser keeps. */
export function useCollapsedColumns(project: string): {
  isCollapsed: (col: Column) => boolean;
  toggle: (col: Column) => void;
} {
  const [collapsed, setCollapsed] = useState<Column[]>(() => read(project));
  useEffect(() => setCollapsed(read(project)), [project]);
  const isCollapsed = useCallback((col: Column) => collapsed.includes(col), [collapsed]);
  const toggle = useCallback(
    (col: Column) => {
      setCollapsed((prev) => {
        const next = prev.includes(col) ? prev.filter((c) => c !== col) : [...prev, col];
        writeLS(keyOf(project), JSON.stringify(next));
        return next;
      });
    },
    [project],
  );
  return { isCollapsed, toggle };
}
