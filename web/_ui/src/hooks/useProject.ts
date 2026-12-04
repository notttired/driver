import { createContext, useContext } from "react";

import type { WebProject } from "../lib/types.ts";

export const ProjectCtx = createContext<WebProject | undefined>(undefined);

export function useProject(): WebProject | undefined {
  return useContext(ProjectCtx);
}
