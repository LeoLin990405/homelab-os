import { httpGet, httpPost } from "../../lib/http";

export interface SpokePresence {
  id: string;
  capabilities: string[];
  lastSeen: number;
  online: boolean;
}

export interface ActionSpecItem {
  name: string;
  tier: "L0" | "L1" | string;
  scope: string;
  capability: string;
  description: string;
  timeoutSec: number;
}

export interface ActionAuditRecord {
  id: string;
  action: string;
  tier: string;
  actor: string;
  spokeId?: string;
  status: "ok" | "error" | "timeout" | string;
  durationMs: number;
  createdAt: number;
  finishedAt: number;
  error?: string;
  result?: unknown;
}

export interface V2ActionsPayload {
  spokes: SpokePresence[];
  catalog: ActionSpecItem[];
  recent: ActionAuditRecord[];
}

export function fetchV2Actions(signal?: AbortSignal): Promise<V2ActionsPayload> {
  return httpGet<V2ActionsPayload>("/api/v2/actions", {
    signal,
    cache: "no-store",
    credentials: "same-origin",
    timeoutMs: 8000,
  });
}

export function runControlPlaneAction(
  action: string,
  args: Record<string, unknown> = {},
): Promise<ActionAuditRecord> {
  return httpPost<ActionAuditRecord>(
    "/api/v2/actions/run",
    { action, args },
    {
      credentials: "same-origin",
      timeoutMs: 32000,
    },
  );
}
