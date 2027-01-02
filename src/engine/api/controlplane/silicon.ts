import { httpGet, httpPost } from "../../../lib/http.ts";

export interface SiliconStatusResponse {
  ok: boolean;
  checkedAt?: number;
  verified?: boolean;
  spokeId?: string;
  durationMs?: number;
  m5?: {
    chip?: string;
    omlxOnline?: boolean;
    splashOnline?: boolean;
    splashModels?: string[];
    videoToolbox?: boolean;
    videoToolboxEncoders?: string[];
    models?: string[];
    hotCacheMax?: string;
    hotCacheWriteThrough?: boolean;
    aneCompile?: boolean;
    anePrefill?: boolean;
    chunkedPrefill?: boolean;
    turboquant?: boolean;
    mtpEnabled?: boolean;
    dflashEnabled?: boolean;
    kvFormat?: string;
    maxConcurrent?: number;
  };
  m4a?: {
    online?: boolean;
    host?: string;
    latencyMs?: number;
    error?: string;
    health?: {
      rss_mb?: number;
      requests_total?: number;
      models?: Array<{ id: string; name: string; backend: string; load_ms: number }>;
      silicon_pool?: {
        hardCeilingMb: number;
        hotMemMb: number;
        hotCacheMb: number;
        osReserveMb: number;
        coldBudgetMb: number;
        coldUsedMb: number;
        totalCommittedMb: number;
        workers: Record<string, { state: string; refs: number; estMemMb: number; idleTtlSec: number }>;
      };
    };
  };
  nucbox?: {
    online?: boolean;
    host?: string;
    latencyMs?: number;
    error?: string;
    health?: {
      node?: string;
      hardware?: {
        driDevice?: string;
        driAvailable?: boolean;
        hardwareEncoders?: string[];
      };
      stats?: {
        jobs_total?: number;
        active_jobs?: number;
        last_selftest?: {
          ok?: boolean;
          preferredCodec?: string;
          bestFps1080p?: number;
          results?: Array<{ codec: string; ok: boolean; wallMs: number; fps1080p: number }>;
        };
      };
    };
  };
  flashQsv?: SiliconStatusResponse["nucbox"];
  ha500Qsv?: SiliconStatusResponse["nucbox"];
  a1706Qsv?: SiliconStatusResponse["nucbox"];
  flashCpuRerank?: {
    online?: boolean;
    host?: string;
    latencyMs?: number;
    error?: string;
    health?: {
      model?: string;
      backendOnline?: boolean;
      rerankCalls?: number;
      lastRerankMs?: number;
      cache?: {
        entries: number;
        maxEntries: number;
        usedBytes: number;
        maxBytes: number;
        hits: number;
        misses: number;
        hitRate: number;
        evictions: number;
      };
    };
  };
  nucboxCpuMicro?: {
    online?: boolean;
    host?: string;
    latencyMs?: number;
    error?: string;
    health?: {
      ocrEngine?: string;
      llmOnline?: boolean;
      llmModels?: string[];
      defaultModel?: string;
      stats?: {
        ocr_calls?: number;
        last_ocr_ms?: number;
        llm_calls?: number;
        last_llm_tps?: number;
        last_llm_ms?: number;
      };
    };
  };
  tidal?: {
    available?: boolean;
    checkedAt?: number;
    vitals?: { ac_power: boolean; idle_sec: number; temp_c: number; load1: number };
    decision?: { admit: boolean; action: string; reason: string; allowed_tasks: string[] };
  };
  fleetTune?: {
    available?: boolean;
    onlineCount?: number;
    compliantCount?: number;
    totalCount?: number;
    nodes?: Array<{
      nodeId: string;
      role: string;
      online: boolean;
      compliant?: boolean;
      issues?: string[];
      governor?: string;
      noTurbo?: number;
      swappiness?: number;
      vfsCachePressure?: number;
      dirtyWritebackCs?: number;
      laptopMode?: number;
      rmemMax?: number;
      dri?: string;
      batteryThreshold?: number;
      hddStates?: string;
    }>;
  };
  mediaIndex?: {
    available?: boolean;
    index?: {
      dbPath?: string;
      assetCount?: number;
      segmentCount?: number;
      totalDurationSec?: number;
      recentAssets?: Array<{ path: string; media_type: string; duration_sec: number; keyframe_count: number; source_node: string }>;
    };
  };
  verification?: {
    available?: boolean;
    verdict?: string;
    timestamp?: string;
    totalMs?: number;
    passed?: number;
    witnesses?: number;
    failed?: number;
    z3Checks?: number;
    quintChecks?: number;
    tlcChecks?: number;
    hypothesisCount?: number;
    results?: Array<{ kind: string; target: string; status: string; ms: number }>;
  };
}

export interface MultimodalMediaHit {
  path: string;
  mediaType: string;
  sourceNode: string;
  durationSec: number;
  startSec: number;
  endSec: number;
  modality: string;
  text: string;
  score: number;
}

export interface MultimodalMediaSearchResponse {
  ok: boolean;
  query: string;
  count: number;
  durationMs?: number;
  hits: MultimodalMediaHit[];
}

export function fetchSiliconStatus(verify = false, signal?: AbortSignal): Promise<SiliconStatusResponse> {
  return httpGet<SiliconStatusResponse>(verify ? "/api/v2/silicon?verify=1" : "/api/v2/silicon", {
    signal,
    cache: "no-store",
    credentials: "same-origin",
    timeoutMs: verify ? 35000 : 12000,
  });
}

export function searchMultimodalMedia(query: string, limit = 12): Promise<MultimodalMediaSearchResponse> {
  return httpPost<MultimodalMediaSearchResponse>(
    "/api/v2/silicon/media/search",
    { query, limit },
    { credentials: "same-origin", timeoutMs: 15000 },
  );
}
