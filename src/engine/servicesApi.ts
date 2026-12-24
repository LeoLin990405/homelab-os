import { tr } from "../i18n/index.ts";
import { expectObject, httpGet, httpPost } from "../lib/http";

export type ServiceProto = "http" | "https" | "tcp" | "udp" | "ssh" | "smb";
export type HostKind = "device" | "gateway" | "unassigned";

export interface HostRef {
  kind: HostKind;
  mac?: string;
}

export interface RegisteredService {
  id: string;
  externalKey?: string;
  host: HostRef;
  ip: string;
  port: number;
  proto: ServiceProto;
  name: string;
  path?: string;
  note?: string;
  source: "manual" | "agent";
  updatedBy: string;
  ownerTokenId?: string;
  revision: number;
  createdAt: number;
  updatedAt: number;
  resolvedIp?: string;
  hostName?: string;
  ipDrifted?: boolean;
  openUrl?: string;
  duplicateCandidate?: boolean;
}

export interface ServicesListResponse {
  ok: boolean;
  corrupt?: boolean;
  count: number;
  services: RegisteredService[];
}

export interface UpsertServicePayload {
  id?: string;
  externalKey?: string;
  hostKind?: HostKind;
  mac?: string;
  ip?: string;
  port: number;
  proto: ServiceProto;
  name: string;
  path?: string;
  note?: string;
  expectedRevision?: number;
}

export interface MaskedAPIToken {
  id: string;
  name: string;
  prefix: string;
  scopes: string[];
  allowedHosts?: string[];
  createdAt: number;
  expiresAt?: number;
  lastUsedAt?: number;
  expired?: boolean;
}

export interface TokensStatusResponse {
  ok: boolean;
  authEnabled: boolean;
  authLocked: boolean;
  mcpEnabled: boolean;
  corrupt: boolean;
  epochReset?: boolean;
  tokens: MaskedAPIToken[];
}

export interface CreateTokenPayload {
  currentPassword: string;
  name: string;
  scopes: string[];
  allowedHosts?: string[];
  ttlDays?: number;
}

export interface CreateTokenResponse {
  ok: boolean;
  token: MaskedAPIToken;
  secret: string;
}

export async function fetchHostServices(
  filter: { hostKind?: HostKind; mac?: string; ip?: string; q?: string },
  signal?: AbortSignal,
): Promise<ServicesListResponse> {
  const qs = new URLSearchParams();
  if (filter.hostKind) qs.set("hostKind", filter.hostKind);
  if (filter.mac) qs.set("mac", filter.mac);
  if (filter.ip) qs.set("ip", filter.ip);
  if (filter.q) qs.set("q", filter.q);
  const suffix = qs.toString() ? `?${qs.toString()}` : "";
  return httpGet<ServicesListResponse>(`/api/v1/services${suffix}`, {
    cache: "no-store",
    signal,
    parse: (raw) => expectObject(raw, tr("宿主机服务列表")) as unknown as ServicesListResponse,
  });
}

export async function upsertHostService(
  payload: UpsertServicePayload,
): Promise<{ ok: boolean; unchanged?: boolean; service: RegisteredService }> {
  return httpPost<{ ok: boolean; unchanged?: boolean; service: RegisteredService }>(
    "/api/v1/services",
    payload as unknown as Record<string, unknown>,
    {
      parse: (raw) =>
        expectObject(raw, tr("宿主机服务保存响应")) as unknown as {
          ok: boolean;
          unchanged?: boolean;
          service: RegisteredService;
        },
    },
  );
}

export async function bindHostService(
  id: string,
  hostKind: "device" | "gateway",
  mac: string,
  expectedRevision: number,
): Promise<{ ok: boolean; service: RegisteredService }> {
  return httpPost<{ ok: boolean; service: RegisteredService }>(
    "/api/v1/services/bind",
    { id, hostKind, mac, expectedRevision },
    {
      parse: (raw) =>
        expectObject(raw, tr("宿主机服务绑定响应")) as unknown as {
          ok: boolean;
          service: RegisteredService;
        },
    },
  );
}

export async function deleteHostService(
  id: string,
  expectedRevision: number,
): Promise<{ ok: boolean }> {
  return httpPost<{ ok: boolean }>(
    "/api/v1/services/delete",
    { id, expectedRevision },
    {
      parse: (raw) => expectObject(raw, tr("宿主机服务删除响应")) as unknown as { ok: boolean },
    },
  );
}

export async function fetchTokensStatus(signal?: AbortSignal): Promise<TokensStatusResponse> {
  return httpGet<TokensStatusResponse>("/api/v1/tokens", {
    cache: "no-store",
    signal,
    parse: (raw) => expectObject(raw, tr("接口令牌状态")) as unknown as TokensStatusResponse,
  });
}

export async function createAPIToken(payload: CreateTokenPayload): Promise<CreateTokenResponse> {
  return httpPost<CreateTokenResponse>(
    "/api/v1/tokens",
    payload as unknown as Record<string, unknown>,
    {
      parse: (raw) => expectObject(raw, tr("创建令牌响应")) as unknown as CreateTokenResponse,
    },
  );
}

export async function revokeAPIToken(id: string, currentPassword: string): Promise<{ ok: boolean }> {
  return httpPost<{ ok: boolean }>(
    "/api/v1/tokens/revoke",
    { id, currentPassword },
    {
      parse: (raw) => expectObject(raw, tr("撤销令牌响应")) as unknown as { ok: boolean },
    },
  );
}

export async function setMCPEnabled(
  enabled: boolean,
  currentPassword: string,
): Promise<{ ok: boolean; mcpEnabled: boolean }> {
  return httpPost<{ ok: boolean; mcpEnabled: boolean }>(
    "/api/v1/mcp/config",
    { enabled, currentPassword },
    {
      parse: (raw) =>
        expectObject(raw, tr("MCP 配置响应")) as unknown as { ok: boolean; mcpEnabled: boolean },
    },
  );
}
