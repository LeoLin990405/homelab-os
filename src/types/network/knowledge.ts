export interface SpokeMemfwStatus {
  available: boolean;
  state?: string;
  memories: number;
  memoryDocs?: number;
  changeEvents?: number;
  pendingCandidates: number;
  conflictsOpen: number;
  sessions?: number;
  turns?: number;
  episodesDone?: number;
  episodesPending?: number;
  summaries24h?: number;
  vaultDiskMb?: number;
  conversationsMb?: number;
  lastRunStatus?: string;
  authoritativeRows?: number;
  error?: string;
}

export interface SpokeQMDStatus {
  available: boolean;
  generation?: string;
  builtAt?: string;
  builtOn?: string;
  activeDocs: number;
  vectorDocs: number;
  missingVectors: number;
  coveragePct: number;
  indexSizeMb?: number;
  collections?: number;
  error?: string;
}

export interface SpokeQdrantStatus {
  online: boolean;
  status?: string;
  collection?: string;
  points: number;
  collections?: number;
  error?: string;
}

export interface SpokeLanceDBStatus {
  online: boolean;
  version?: string;
  embedModel?: string;
  ollamaOk: boolean;
  diskMb?: number;
  sources: number;
  chunks: number;
  links: number;
  error?: string;
}

export interface SpokeVectorEmbedderStatus {
  id?: string;
  label?: string;
  role?: string;
  weight?: number;
  model?: string;
  online: boolean;
  latencyMs?: number;
  tunnelUnit?: string;
  tunnelActive?: boolean;
  chunksLastRun?: number;
  error?: string;
}

export interface SpokeVectorSourceProgress {
  id: string;
  domain?: string;
  total: number;
  indexed: number;
  pending: number;
  upsertedLastRun?: number;
  chunksLastRun?: number;
  error?: string;
}

export interface SpokeMemfwAdapterStatus {
  ok: boolean;
  admitted: number;
  synced: number;
  finishedAt?: string;
  durationMs?: number;
  timerActive: boolean;
}

export interface SpokeVectorWorkflowStatus {
  nodeId?: string;
  status?: string;
  ok: boolean;
  running: boolean;
  trigger?: string;
  scope?: string;
  startedAt?: string;
  finishedAt?: string;
  durationMs?: number;
  timerActive: boolean;
  nextRun?: string;
  embedder?: SpokeVectorEmbedderStatus;
  embedders?: SpokeVectorEmbedderStatus[];
  sources?: SpokeVectorSourceProgress[];
  memfwAdapter?: SpokeMemfwAdapterStatus;
  errors?: string[];
}

export interface SpokeKnowledgeSnapshot {
  updatedAt?: number;
  memfw?: SpokeMemfwStatus;
  qmd?: SpokeQMDStatus;
  qdrant?: SpokeQdrantStatus;
  lancedb?: SpokeLanceDBStatus;
  vectorWorkflow?: SpokeVectorWorkflowStatus;
}
