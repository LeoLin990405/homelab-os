import { tr } from "../i18n/index.ts";
import { expectObject, httpDelete, httpGet, httpPost, HttpError } from "../lib/http.ts";
import { withTicketConfirm } from "../lib/confirm.ts";

function warnNonAbort(scope: string, err: unknown): void {
  if (err instanceof DOMException && err.name === "AbortError") return;
  if (err instanceof Error && err.name === "AbortError") return;
  console.warn(`[${scope}]`, err);
}

export interface PingProbeItem {
  id: string;
  label: string;
  host: string;
  latencyMs?: number;
  lost?: boolean;
  state?: string;
}

export interface DevicePolicyRecord {
  policyVersion?: number;
  mac: string;
  name: string;
  ip?: string;
  downMbps: number;
  upMbps: number;
  scheduleEnabled: boolean;
  weekdayStart: string;
  weekdayEnd: string;
  weekendStart: string;
  weekendEnd: string;
  weeklyMask?: number[];
  dailyQuotaGb: number;
  quotaAction: "throttle_1m" | "block";
  overrideUntil?: number;
  appBlocks?: string[];
  enabled: boolean;
  updatedAt?: number;
}

export interface DeviceRuntime {
  state: "ready" | "inactive" | "scheduled" | "quota-limit" | "quota-block" | "override";
  downMbps: number;
  upMbps: number;
  usedBytes?: number;
  quotaUnknown?: boolean;
  legacy?: boolean;
}

export interface DeviceControlResponse {
  policyVersion?: number;
  armed?: boolean;
  operatorMac?: string;
  runtime?: Record<string, DeviceRuntime>;
  checkedAt?: number;
  error?: string;
  antiRandomMac: boolean;
  devices: DevicePolicyRecord[];
}

export interface ZoneFirewallRule {
  id: string;
  srcZone: "internal" | "iot" | "vpn" | "external" | "gateway";
  dstZone: "internal" | "iot" | "vpn" | "external" | "gateway";
  name: string;
  action: "allow" | "limit" | "block";
  protoPort: string;
  enabled: boolean;
  builtin?: boolean;
  kernelEnforced?: boolean;
  hits?: number;
}

export interface ZoneFirewallResponse {
  rules: ZoneFirewallRule[];
  iotCount: number;
}

export async function fetchObservePings(signal?: AbortSignal): Promise<PingProbeItem[] | null> {
  try {
    const data = await httpGet<{ pings?: unknown }>("/api/v1/observe/overview", {
      signal,
      parse: (raw) => expectObject(raw, tr("观测探测")),
    });
    return Array.isArray(data.pings) ? (data.pings as PingProbeItem[]) : null;
  } catch (err) {
    warnNonAbort("fetchObservePings", err);
    return null;
  }
}

export async function fetchDeviceControlPolicies(signal?: AbortSignal): Promise<DeviceControlResponse | null> {
  try {
    const data = await httpGet<DeviceControlResponse>("/api/v1/policy/device-control", {
      signal,
      parse: (raw) => {
        const obj = expectObject(raw, tr("设备策略"));
        if (!Array.isArray(obj.devices)) throw new Error(tr("设备策略缺少 devices"));
        return obj as unknown as DeviceControlResponse;
      },
    });
    return data;
  } catch (err) {
    warnNonAbort("fetchDeviceControlPolicies", err);
    return null;
  }
}

export async function prepareDevicePolicy(device: DevicePolicyRecord): Promise<{ ticket?: string; error?: string }> {
  try {
    return await httpPost<{ ticket?: string; error?: string }>(
      "/api/v1/policy/device-control",
      {
        action: "prepare",
        preview: device,
      },
      { parse: (raw) => expectObject(raw, tr("设备策略预览")) }
    );
  } catch (err) {
    if (err instanceof HttpError) return { error: err.message || tr("无法确认") };
    warnNonAbort("prepareDevicePolicy", err);
    return { error: tr("无法连接网关") };
  }
}

export async function saveDeviceControlPolicy(
  device: DevicePolicyRecord,
  ticket?: string
): Promise<{
  ok: boolean;
  device?: DevicePolicyRecord;
  kernelApplied?: boolean;
  kernelMessage?: string;
  error?: string;
}> {
  try {
    return await withTicketConfirm(
      async () => {
        const prep = await prepareDevicePolicy(device);
        if (!prep.ticket) throw new Error(prep.error || tr("无法获取策略确认票据"));
        return prep.ticket;
      },
      async (resolvedTicket) => {
        const res = await httpPost<{
          ok?: boolean;
          device?: DevicePolicyRecord;
          kernelApplied?: boolean;
          kernelMessage?: string;
          error?: string;
        }>(
          "/api/v1/policy/device-control",
          { action: "upsert", device, ticket: resolvedTicket },
          { parse: (raw) => expectObject(raw, tr("保存设备策略")) }
        );
        return { ...res, ok: Boolean(res.ok) };
      },
      ticket
    );
  } catch (err) {
    if (err instanceof HttpError) return { ok: false, error: err.message || tr("保存失败") };
    warnNonAbort("saveDeviceControlPolicy", err);
    return { ok: false, error: err instanceof Error && err.message ? err.message : tr("网络请求失败") };
  }
}

export async function deleteDeviceControlPolicy(
  mac: string,
  revision?: number
): Promise<{ ok: boolean; kernelApplied?: boolean; kernelMessage?: string; error?: string }> {
  try {
    const query = new URLSearchParams({ mac });
    if (revision != null) query.set("revision", String(revision));
    const res = await httpDelete<{ ok?: boolean; kernelApplied?: boolean; kernelMessage?: string; error?: string }>(
      `/api/v1/policy/device-control?${query}`,
      { parse: (raw) => expectObject(raw, tr("移除设备策略")) }
    );
    return { ...res, ok: Boolean(res.ok) };
  } catch (err) {
    if (err instanceof HttpError) return { ok: false, error: err.message || tr("移除失败") };
    warnNonAbort("deleteDeviceControlPolicy", err);
    return { ok: false, error: tr("网络请求失败") };
  }
}

export async function extendDeviceControl30m(
  mac: string,
  name?: string,
  ip?: string
): Promise<{
  ok: boolean;
  device?: DevicePolicyRecord;
  kernelApplied?: boolean;
  kernelMessage?: string;
  error?: string;
}> {
  try {
    const res = await httpPost<{
      ok?: boolean;
      device?: DevicePolicyRecord;
      kernelApplied?: boolean;
      kernelMessage?: string;
      error?: string;
    }>(
      "/api/v1/policy/device-control",
      {
        action: "override30m",
        mac,
        device: { mac, name, ip },
      },
      { parse: (raw) => expectObject(raw, tr("临时放行响应")) }
    );
    return { ...res, ok: Boolean(res.ok) };
  } catch (err) {
    if (err instanceof HttpError) return { ok: false, error: err.message || tr("延长失败") };
    warnNonAbort("extendDeviceControl30m", err);
    return { ok: false, error: tr("网络请求失败") };
  }
}

export async function toggleAntiRandomMac(
  enabled: boolean
): Promise<{ ok: boolean; antiRandomMac?: boolean; kernelApplied?: boolean; kernelMessage?: string }> {
  try {
    const res = await httpPost<{
      ok?: boolean;
      antiRandomMac?: boolean;
      kernelApplied?: boolean;
      kernelMessage?: string;
    }>(
      "/api/v1/policy/device-control",
      {
        action: "anti_random_mac",
        antiRandomMac: enabled,
      },
      { parse: (raw) => expectObject(raw, tr("防随机 MAC 响应")) }
    );
    return { ...res, ok: Boolean(res.ok) };
  } catch (err) {
    warnNonAbort("toggleAntiRandomMac", err);
    return { ok: false };
  }
}

export async function fetchZoneFirewall(signal?: AbortSignal): Promise<ZoneFirewallResponse | null> {
  try {
    return await httpGet<ZoneFirewallResponse>("/api/v1/policy/zones", {
      signal,
      parse: (raw) => {
        const obj = expectObject(raw, tr("安全区防火墙"));
        if (!Array.isArray(obj.rules)) throw new Error(tr("安全区防火墙缺少 rules"));
        return obj as unknown as ZoneFirewallResponse;
      },
    });
  } catch (err) {
    warnNonAbort("fetchZoneFirewall", err);
    return null;
  }
}

export async function mutateZoneFirewall(payload: {
  action: "toggle" | "add" | "delete";
  id?: string;
  enabled?: boolean;
  rule?: Omit<ZoneFirewallRule, "id" | "enabled" | "builtin" | "hits">;
}): Promise<{ ok: boolean; rules?: ZoneFirewallRule[]; nftApplied?: boolean; nftMessage?: string; error?: string }> {
  try {
    const res = await httpPost<{
      ok?: boolean;
      rules?: ZoneFirewallRule[];
      nftApplied?: boolean;
      nftMessage?: string;
      error?: string;
    }>("/api/v1/policy/zones", payload, {
      parse: (raw) => expectObject(raw, tr("安全区规则变更")),
    });
    return { ...res, ok: Boolean(res.ok) };
  } catch (err) {
    if (err instanceof HttpError) return { ok: false, error: err.message || tr("操作失败") };
    warnNonAbort("mutateZoneFirewall", err);
    return { ok: false, error: tr("网络请求失败") };
  }
}
