import { runControlPlaneAction } from "../../engine/api/controlPlaneApi";

export type CandidateCategory = "remember" | "nightly" | "approved" | "rejected";
export type MemfwLayer = "current" | "consolidated" | "anchor";

export interface MemfwCandidateSuggestion {
  memory_id: string;
  title: string;
  kind: string;
  score: number;
}

export interface MemfwCandidateItem {
  relativePath: string;
  path?: string;
  category: CandidateCategory;
  title: string;
  body?: string;
  status?: string;
  applied_memory_id?: string | null;
  tags?: string[];
  related?: string[];
  suggestions?: MemfwCandidateSuggestion[];
  signalCount?: number;
  isEmpty?: boolean;
  updatedAt?: number;
}

export interface MemfwOverviewData {
  ok?: boolean;
  vaultDir?: string;
  status?: {
    available: boolean;
    state?: string;
    memories?: number;
    memoryDocs?: number;
    changeEvents?: number;
    conflictsOpen?: number;
    pendingCandidates?: number;
    vaultDiskMb?: number;
    sessions?: number;
    turns?: number;
  };
  stats?: {
    memories?: number;
    memory_count?: number;
    layers?: { current?: number; consolidated?: number; anchor?: number };
    layer_counts?: { current?: number; consolidated?: number; anchor?: number };
    tiers?: { hot?: number; cold?: number };
    hot_count?: number;
    cold_count?: number;
  };
  candidates: {
    remember: number;
    nightly: number;
    approved: number;
    rejected: number;
  };
  updatedAt?: number;
}

export interface MemfwCandidatesListResponse {
  ok?: boolean;
  category: CandidateCategory;
  counts: { remember: number; nightly: number; approved: number; rejected: number };
  items: MemfwCandidateItem[];
}

export interface MemfwMemoryListItem {
  id: string;
  title: string;
  layer?: string;
  tier?: string;
  score?: number;
  source?: string;
  updated_at?: string;
  stub?: boolean;
}

export interface MemfwMemoryDetail {
  ok?: boolean;
  id: string;
  title: string;
  layer?: string;
  tier?: string;
  source?: string;
  privacy?: string;
  status?: string;
  tags?: string[];
  related?: string[];
  created_at?: string;
  updated_at?: string;
  body?: string;
}

async function execMemfw<T>(action: string, args: Record<string, unknown> = {}): Promise<T> {
  const rec = await runControlPlaneAction(action, args);
  return (rec.result ?? {}) as T;
}

export const fetchMemfwOverview = () => execMemfw<MemfwOverviewData>("memfw.overview");

export const fetchMemfwCandidates = (params: {
  category: CandidateCategory;
  query?: string;
  includeExpired?: boolean;
  limit?: number;
}) => execMemfw<MemfwCandidatesListResponse>("memfw.candidates_list", params);

export const previewMemfwCandidate = (relativePath: string) =>
  execMemfw<Record<string, unknown>>("memfw.candidate_preview", { relativePath });

export interface MemfwBatchApplyResult {
  ok?: boolean;
  batch?: boolean;
  total?: number;
  appliedCount?: number;
  alreadyAppliedCount?: number;
  failedCount?: number;
  applied?: Array<{ relativePath: string; memoryId?: string }>;
  alreadyApplied?: Array<{ relativePath: string; memoryId?: string }>;
  failed?: Array<{ relativePath: string; error: string }>;
}

export interface MemfwBatchRejectResult {
  ok?: boolean;
  batch?: boolean;
  moved?: number;
  skipped?: number;
  failedCount?: number;
  failed?: Array<{ relativePath: string; error: string }>;
}

export const applyMemfwCandidate = (relativePath: string, overrideTombstone = false) =>
  execMemfw<Record<string, unknown>>("memfw.candidate_apply", { relativePath, overrideTombstone });

export const applyMemfwCandidatesBatch = (relativePaths: string[], overrideTombstone = false) =>
  execMemfw<MemfwBatchApplyResult>("memfw.candidate_apply", { relativePaths, overrideTombstone });

export const rejectMemfwCandidate = (params: {
  relativePath?: string;
  relativePaths?: string[];
  bulkEmptyNightly?: boolean;
}) => execMemfw<MemfwBatchRejectResult & Record<string, unknown>>("memfw.candidate_reject", params);

export const searchMemfwMemories = (params: { query?: string; layer?: string; limit?: number }) =>
  execMemfw<{ ok?: boolean; mode?: string; total?: number; results?: MemfwMemoryListItem[] }>("memfw.search", params);

export const showMemfwMemory = (memoryId: string) =>
  execMemfw<MemfwMemoryDetail>("memfw.show", { memoryId });

export const addMemfwMemory = (params: { title: string; body: string; layer?: MemfwLayer; privacy?: string }) =>
  execMemfw<{ ok?: boolean; output?: string }>("memfw.add", params);

export const setMemfwMemoryLayer = (memoryId: string, layer: MemfwLayer) =>
  execMemfw<{ ok?: boolean; memoryId?: string; layer?: string }>("memfw.layer_set", { memoryId, layer });

export const runMemfwDream = (mode: "dream" | "expire") =>
  execMemfw<{ ok?: boolean; mode?: string; result?: unknown }>("memfw.dream_run", { mode });
