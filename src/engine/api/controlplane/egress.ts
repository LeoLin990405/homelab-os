import { httpGet } from "../../../lib/http.ts";

export interface EgressLaneResult {
  id: string;
  label: string;
  online: boolean;
  ip?: string;
  country?: string;
  countryCode?: string;
  city?: string;
  asn?: number;
  org?: string;
  isp?: string;
  ipType?: string;
  purityScore?: number;
  grade?: string;
  colo?: string;
  latencyMs?: number;
  error?: string;
}

export interface EgressTargetResult {
  name: string;
  category?: string;
  lane: string;
  url: string;
  reachable: boolean;
  httpStatus?: number;
  latencyMs?: number;
  riskFlag?: string;
  exitHint?: string;
  error?: string;
}

export interface ClaudeTrustFactor {
  id: string;
  label: string;
  status: "pass" | "warn" | "fail" | string;
  detail: string;
  delta: number;
}

export interface ClaudeTrustReport {
  score: number;
  grade: string;
  verdict: string;
  laneId?: string;
  exitIp?: string;
  factors: ClaudeTrustFactor[];
}

export interface DNSResolverCheck {
  name: string;
  address: string;
  scope: string;
  status: string;
  detail?: string;
}

export interface DNSLeakReport {
  leaking: boolean;
  summary: string;
  directCountry?: string;
  proxyCountry?: string;
  resolvers: DNSResolverCheck[];
}

export interface EgressPingLane {
  id: string;
  label: string;
  reachable: boolean;
  tcpMs?: number;
  httpMs?: number;
  httpStatus?: number;
  error?: string;
}

export interface EgressPingResult {
  target: string;
  checkedAt: number;
  lanes: EgressPingLane[];
}

export interface EgressGuardrails {
  stunReject: boolean;
  resiConfigured: boolean;
  resiProxyListening: boolean;
  failoverCronActive: boolean;
  peerWatchActive: boolean;
  weeklyAuditActive: boolean;
}

export interface EgressAuditResult {
  checkedAt: number;
  lanes: EgressLaneResult[];
  targets: EgressTargetResult[];
  guardrails: EgressGuardrails;
  claudeTrust?: ClaudeTrustReport;
  dnsLeak?: DNSLeakReport;
}

export function fetchEgressAudit(refresh = false, signal?: AbortSignal): Promise<EgressAuditResult> {
  return httpGet<EgressAuditResult>(refresh ? "/api/v2/egress/audit?refresh=1" : "/api/v2/egress/audit", {
    signal,
    cache: "no-store",
    credentials: "same-origin",
    timeoutMs: 25000,
  });
}

export function fetchEgressPing(target: string, signal?: AbortSignal): Promise<EgressPingResult> {
  return httpGet<EgressPingResult>(`/api/v2/egress/ping?target=${encodeURIComponent(target)}`, {
    signal,
    cache: "no-store",
    credentials: "same-origin",
    timeoutMs: 18000,
  });
}
