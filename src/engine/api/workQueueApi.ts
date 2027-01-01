import { httpGet, httpPost } from "../../lib/http";

export interface WorkQueueLaneMetrics {
  lane: string;
  priority: number;
  queued: number;
  running: number;
  completed: number;
  deadLetter: number;
  eventsCount: number;
  p95Ms: number;
}

export interface WorkQueueBreaker {
  backend: string;
  fallback: string;
  state: "closed" | "open" | "half_open" | string;
  consecFails: number;
  threshold: number;
  openUntilMs?: number;
  totalCalls: number;
  totalFails: number;
  lastLatencyMs?: number;
  lastError?: string;
}

export interface WorkQueueVideoBoost {
  active: boolean;
  untilMs?: number;
  reason?: string;
  bulkNode?: string;
  bulkRttMs?: number;
}

export interface WorkQueueVideoRoute {
  bulkGroup: string;
  bulkNode: string;
  bulkRttMs: number;
  udpEnabled: boolean;
  candidates?: string[];
  domesticMode: string;
  hwDecode: string;
  qsvTranscode: string;
}

export interface WorkQueueJob {
  id: string;
  idempotencyKey?: string;
  lane: string;
  priority: number;
  app: string;
  kind: string;
  targetNode?: string;
  status: string;
  attempt: number;
  maxAttempts: number;
  fenceToken: number;
  workerId?: string;
  lastError?: string;
  updatedAtMs: number;
}

export interface WorkQueueEvent {
  seq: number;
  tsMs: number;
  lane: string;
  app: string;
  kind: string;
  nodeId?: string;
  jobId?: string;
  latencyMs?: number;
  ok: boolean;
  summary: string;
}

export interface WorkQueueSnapshot {
  ok: boolean;
  composedLibraries?: string[];
  lanes: WorkQueueLaneMetrics[];
  breakers: WorkQueueBreaker[];
  videoBoost: WorkQueueVideoBoost;
  videoRoute: WorkQueueVideoRoute;
  jobs: WorkQueueJob[];
  dlq: WorkQueueJob[];
  events: WorkQueueEvent[];
}

export function fetchWorkQueue(lane = "all", limit = 40): Promise<WorkQueueSnapshot> {
  const qs = new URLSearchParams({ lane, limit: String(limit) });
  return httpGet<WorkQueueSnapshot>(`/api/v2/workqueue?${qs.toString()}`);
}

export function setVideoBoostMode(active: boolean, ttlSec = 3600, reason = "online-video-playback"): Promise<{ ok: boolean; videoBoost: WorkQueueVideoBoost; videoRoute: WorkQueueVideoRoute }> {
  return httpPost("/api/v2/workqueue/video-mode", { active, ttlSec, reason });
}

export function replayDeadLetterJob(jobId: string): Promise<{ ok: boolean; job: WorkQueueJob }> {
  return httpPost("/api/v2/workqueue/jobs/replay", { jobId });
}
