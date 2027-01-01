import { httpGet, httpPost } from "../../../lib/http.ts";

export interface ComputeActiveProc {
  hostId?: string;
  hostName?: string;
  pid: number;
  name: string;
  category?: "compile" | "agent" | "inference" | "workload" | string;
  cpuPct: number;
  memPct: number;
  tempC?: number;
}

export interface TaskTestResult {
  passed: number;
  failed: number;
  skipped: number;
  reruns?: number;
  category?: string;
  commit?: string;
  manifest?: string;
  failures?: string[];
}

export interface ScheduledTaskSummary {
  id: string;
  title: string;
  repo?: string;
  weight: string;
  needSlots: number;
  needMemGb: number;
  status: string;
  claimedBy?: string;
  submittedBy: string;
  progress?: string;
  leaseExpiresAt?: number;
  startedAt?: number;
}

export interface ScheduledTask {
  id: string;
  title: string;
  repo?: string;
  weight: "light" | "medium" | "heavy" | string;
  needSlots: number;
  needMemGb: number;
  needOs?: string;
  needTools?: string[];
  preferredHost?: string;
  cmd?: string;
  cwd?: string;
  priority: number;
  submittedBy: string;
  claimedBy?: string;
  assignedHost?: string;
  assignedName?: string;
  leaseId?: string;
  leaseExpiresAt?: number;
  ttlSec: number;
  status: "queued" | "ready" | "claimed" | "running" | "done" | "failed" | "cancelled" | "expired" | string;
  queuePos?: number;
  waitReason?: string;
  progress?: string;
  jobId?: string;
  exitCode?: number;
  summary?: string;
  testResult?: TaskTestResult;
  evidencePath?: string;
  version: number;
  createdAt: number;
  claimedAt?: number;
  finishedAt?: number;
  updatedAt: number;
}

export interface ComputeSchedulerSnapshot {
  totalSlots: number;
  usedSlots: number;
  freeSlots: number;
  activeCount: number;
  readyCount: number;
  queuedCount: number;
  activeLeases: ScheduledTask[];
  readyTasks: ScheduledTask[];
  queuedTasks: ScheduledTask[];
  recentTasks: ScheduledTask[];
  wakeableNodes: { id: string; name: string; os?: string; role?: string }[];
}

export interface ComputeNodeCapacity {
  id: string;
  name: string;
  role?: string;
  group?: string;
  os?: string;
  online: boolean;
  powerMode?: string;
  cores: number;
  load1?: number;
  loadRatio?: number;
  memTotalGb?: number;
  memUsedGb?: number;
  memAvailGb?: number;
  tempC?: number;
  maxTempC?: number;
  batteryPct?: number;
  locked?: boolean;
  status: "idle" | "busy" | "hot" | "standby" | "offline" | string;
  idleScore: number;
  reasons?: string[];
  tools?: string[];
  maxSlots?: number;
  usedSlots?: number;
  freeSlots?: number;
  reservedMemGb?: number;
  remainingMemGb?: number;
  canAccept?: string[];
  activeTasks?: ScheduledTaskSummary[];
  activeProcs?: ComputeActiveProc[];
}

export interface ManagedJob {
  id: string;
  host: string;
  hostName?: string;
  label?: string;
  cmd: string;
  cwd?: string;
  actor?: string;
  taskId?: string;
  leaseId?: string;
  timeoutSec?: number;
  status: "running" | "ok" | "error" | "cancelled" | string;
  exitCode?: number;
  durationMs?: number;
  stdout?: string;
  stderr?: string;
  error?: string;
  startedAt: number;
  finishedAt?: number;
}

export interface ComputeCapacityResponse {
  ok?: boolean;
  generatedAt: number;
  summary: {
    total: number;
    online: number;
    idle: number;
    busy: number;
    hot: number;
    standby: number;
  };
  recommended: ComputeNodeCapacity[];
  nodes: ComputeNodeCapacity[];
  activeJobs?: ComputeActiveProc[];
  managedJobs?: ManagedJob[];
  scheduler?: ComputeSchedulerSnapshot;
}

export interface ManagedJobsResponse {
  ok?: boolean;
  jobs: ManagedJob[];
}

export function fetchComputeCapacity(
  params?: { os?: string; minMemGb?: number },
  signal?: AbortSignal,
): Promise<ComputeCapacityResponse> {
  const qs = new URLSearchParams();
  if (params?.os && params.os !== "all") qs.set("os", params.os);
  if (typeof params?.minMemGb === "number" && params.minMemGb > 0) qs.set("minMemGb", String(params.minMemGb));
  const suffix = qs.toString() ? `?${qs.toString()}` : "";
  return httpGet<ComputeCapacityResponse>(`/api/v2/compute/capacity${suffix}`, {
    signal,
    cache: "no-store",
    credentials: "same-origin",
    timeoutMs: 10000,
  });
}

export function fetchManagedJobs(signal?: AbortSignal): Promise<ManagedJobsResponse> {
  return httpGet<ManagedJobsResponse>("/api/v2/jobs", {
    signal,
    cache: "no-store",
    credentials: "same-origin",
    timeoutMs: 8000,
  });
}

export function runManagedJob(payload: {
  host: string;
  cmd: string;
  label?: string;
  cwd?: string;
}): Promise<{ ok: boolean; job: ManagedJob }> {
  return httpPost<{ ok: boolean; job: ManagedJob }>("/api/v2/jobs/run", payload, {
    credentials: "same-origin",
    timeoutMs: 15000,
  });
}

export function cancelManagedJob(id: string): Promise<{ ok: boolean; job?: ManagedJob }> {
  return httpPost<{ ok: boolean; job?: ManagedJob }>(
    "/api/v2/jobs/cancel",
    { id },
    { credentials: "same-origin", timeoutMs: 8000 },
  );
}

export function cancelScheduledTask(
  taskId: string,
  summary = "cancelled via console",
): Promise<{ ok: boolean; task?: ScheduledTask }> {
  return httpPost<{ ok: boolean; task?: ScheduledTask }>(
    "/api/v2/compute/tasks/complete",
    { taskId, status: "cancelled", summary },
    { credentials: "same-origin", timeoutMs: 8000 },
  );
}
