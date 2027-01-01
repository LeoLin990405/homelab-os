import { httpGet, httpPost } from "../../../lib/http.ts";

export interface MobileShadowrocketGroup {
  name: string;
  type: string;
  intervalSec?: number;
  toleranceMs?: number;
  regex?: string;
  hasNegativeLookahead: boolean;
}

export interface MobileShadowrocketConfigSummary {
  exists: boolean;
  filename: string;
  displayPath: string;
  version: string;
  sizeBytes: number;
  updatedAt: number;
  totalLines: number;
  dnsDirectSystem: boolean;
  dnsDirectFallbackProxy: boolean;
  ipv6Disabled: boolean;
  dnsServer?: string;
  groups: MobileShadowrocketGroup[];
  quicRejectCount: number;
  directCidrCount: number;
  agyRuleCount: number;
  aiRuleCount: number;
  cnDirectDomainCount: number;
  hasGeoipCn: boolean;
  ruleSetUrls: string[];
  directPublicIps: string[];
  cnDirectDomains: string[];
}

export interface MobileShadowrocketWiFiFile {
  name: string;
  path: string;
  size: number;
  date?: string;
  allowDelete: boolean;
}

export interface MobileShadowrocketWiFiStatus {
  host: string;
  url: string;
  reachable: boolean;
  latencyMs?: number;
  files?: MobileShadowrocketWiFiFile[];
  hasTargetConfig: boolean;
  duplicateTargets: number;
  error?: string;
  hint?: string;
}

export interface MobileShadowrocketVerifyItem {
  id: string;
  category: "config" | "ruleset" | "derp" | "agy" | "wifi";
  label: string;
  target?: string;
  status: "pass" | "warn" | "fail";
  httpCode?: number;
  latencyMs?: number;
  detail: string;
}

export interface MobileShadowrocketVerifyReport {
  checkedAt: number;
  passed: number;
  warned: number;
  failed: number;
  allPass: boolean;
  checks: MobileShadowrocketVerifyItem[];
}

export interface MobileShadowrocketResponse {
  ok: boolean;
  phoneName?: string;
  phoneNodeId?: string;
  defaultPhoneHost?: string;
  spokeId?: string;
  durationMs?: number;
  config: MobileShadowrocketConfigSummary;
  wifi: MobileShadowrocketWiFiStatus;
  verification?: MobileShadowrocketVerifyReport;
}

export interface MobileShadowrocketActionRequest {
  op: "push_wifi" | "clean_wifi_dups" | "add_direct_domain" | "remove_direct_domain";
  phoneHost?: string;
  domain?: string;
  pushWifi?: boolean;
}

export interface MobileShadowrocketActionResponse {
  ok: boolean;
  op?: string;
  domain?: string;
  changed?: boolean;
  uploadedFile?: string;
  bytes?: number;
  cleanedOld?: number;
  cleaned?: number;
  wifiPushError?: string;
  wifiPush?: {
    ok: boolean;
    uploadedFile?: string;
    cleanedOld?: number;
    wifi?: MobileShadowrocketWiFiStatus;
  };
  wifi?: MobileShadowrocketWiFiStatus;
  config?: MobileShadowrocketConfigSummary;
  durationMs?: number;
}

export function fetchMobileShadowrocket(
  opts?: { verify?: boolean; phoneHost?: string },
  signal?: AbortSignal,
): Promise<MobileShadowrocketResponse> {
  const params = new URLSearchParams();
  if (opts?.verify) params.set("verify", "1");
  if (opts?.phoneHost?.trim()) params.set("phoneHost", opts.phoneHost.trim());
  const qs = params.toString() ? `?${params.toString()}` : "";
  return httpGet<MobileShadowrocketResponse>(`/api/v2/mobile/shadowrocket${qs}`, {
    signal,
    cache: "no-store",
    credentials: "same-origin",
    timeoutMs: opts?.verify ? 30000 : 12000,
  });
}

export function runMobileShadowrocketAction(
  req: MobileShadowrocketActionRequest,
): Promise<MobileShadowrocketActionResponse> {
  return httpPost<MobileShadowrocketActionResponse>("/api/v2/mobile/shadowrocket/action", { ...req }, {
    credentials: "same-origin",
    timeoutMs: 30000,
  });
}
