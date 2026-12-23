import { tr } from "../../i18n/index.ts";
import { useDeferPageUpdate } from "../../engine/pageUpdate.ts";
import { pollVisible } from "../../engine/visiblePolling";
import React, { useCallback, useEffect, useRef, useState } from "react";
import {
  deleteDeviceControlPolicy,
  extendDeviceControl30m,
  fetchDeviceControlPolicies,
  prepareDevicePolicy,
  saveDeviceControlPolicy,
  type DeviceControlResponse,
  type DevicePolicyRecord,
} from "../../engine/policy6Api";
import type { ClientDevice } from "../../types/network";
import { WeeklySchedule, countBlockedHours, getEffectiveWeeklyMask, SPEED_STOPS, QUOTA_STOPS } from "./WeeklySchedule";
import { UniFiSlider } from "./UniFiPrimitives";
import { controlStore, deviceControl, isPaused } from "../control/controlModel";
import { useControlStatus } from "../control/controlHooks";
import "./device-policy.css";

export function useDevicePolicies(active = true) {
  const [data, setData] = useState<DeviceControlResponse | null>(null);
  const [failed, setFailed] = useState(false);
  const request = useRef<AbortController | null>(null);
  const refresh = useCallback(async () => {
    request.current?.abort();
    const ctrl = new AbortController();
    request.current = ctrl;
    const result = await fetchDeviceControlPolicies(ctrl.signal);
    if (ctrl.signal.aborted) return;
    setFailed(!result);
    if (result) setData(result);
  }, []);
  useEffect(() => {
    if (!active) return;
    return pollVisible(
      refresh,
      () => {
        request.current?.abort();
      },
      30_000,
      true,
    );
  }, [active, refresh]);
  return { data, refresh, failed };
}

export function newDevicePolicy(client: Pick<ClientDevice, "name" | "alias" | "ip" | "mac">): DevicePolicyRecord {
  return {
    mac: client.mac.toUpperCase(),
    name: client.alias || client.name,
    ip: client.ip,
    downMbps: 0,
    upMbps: 0,
    scheduleEnabled: false,
    weekdayStart: "22:30",
    weekdayEnd: "07:00",
    weekendStart: "23:30",
    weekendEnd: "07:30",
    dailyQuotaGb: 0,
    quotaAction: "throttle_1m",
    enabled: true,
  };
}

const speed = (n: number) => (n > 0 ? n + " Mbps" : tr("不限速"));
const quota = (n: number) => (n > 0 ? n + " GB" : tr("不限额"));
const hours = (d: DevicePolicyRecord) => countBlockedHours(getEffectiveWeeklyMask(d));
export function policySummary(d: DevicePolicyRecord) {
  return (
    [
      d.upMbps > 0 && "↑ " + speed(d.upMbps),
      d.downMbps > 0 && "↓ " + speed(d.downMbps),
      d.scheduleEnabled &&
        (d.weeklyMask?.length === 7
          ? tr("每周断网 {0} 小时", hours(d))
          : tr("工作日 {0}–{1}，周末 {2}–{3} 断网", d.weekdayStart, d.weekdayEnd, d.weekendStart, d.weekendEnd)),
      d.dailyQuotaGb > 0 &&
        tr("每日 {0}{1}", quota(d.dailyQuotaGb), (d.quotaAction === "block" ? tr(" 后断外网") : tr(" 后降至 1 Mbps"))),
    ]
      .filter(Boolean)
      .join(" / ") || tr("不限制")
  );
}
export function policyState(data: DeviceControlResponse | null, d: DevicePolicyRecord) {
  if (!data || !data.armed || data.error || !data.checkedAt || Date.now() / 1000 - data.checkedAt > 100)
    return tr("未确认");
  const rt = data.runtime?.[d.mac];
  if (!rt) return tr("未确认");
  if (rt.state === "override") return tr("临时放行");
  if (rt.legacy) return rt.downMbps ? tr("下载限速中，其他旧设置待确认") : tr("旧设置待确认");
  if (rt.quotaUnknown && rt.state !== "scheduled") return tr("配额数据缺失");
  return {
    inactive: tr("已停用"),
    scheduled: tr("排期断网"),
    "quota-limit": tr("已达配额，限速 1 Mbps"),
    "quota-block": tr("已达配额，断外网"),
    ready: rt.downMbps || rt.upMbps ? tr("限速中") : tr("已启用"),
  }[rt.state];
}

type PolicySource = ReturnType<typeof useDevicePolicies>;
type PolicyTarget = { client: ClientDevice; onOpenPolicy?: (mac: string) => void };

export function managedDevices(records: DevicePolicyRecord[]) {
  const macs = new Set<string>();
  for (const d of records) {
    if (
      d.enabled &&
      (d.downMbps > 0 || (d.policyVersion === 1 && (d.upMbps > 0 || d.scheduleEnabled || d.dailyQuotaGb > 0)))
    ) {
      macs.add(d.mac.toUpperCase());
    }
  }
  return macs;
}

export function DetailPolicy({ client, onOpenPolicy, source }: PolicyTarget & { source: PolicySource }) {
  if (!client.mac) return null;
  return <DevicePolicyEditor client={client} source={source} onOpenPolicy={onOpenPolicy} />;
}
export function DevicePolicyEditor({
  client,
  source,
  onOpenPolicy,
  hideStatus = false,
}: PolicyTarget & { source: PolicySource; hideStatus?: boolean }) {
  const { data, failed, refresh } = source;
  if (!data)
    return (
      <button type="button" className="u5-btn" onClick={refresh}>
        {failed ? tr("读取失败，重试") : tr("正在读取设备策略")}
      </button>
    );
  if (data.policyVersion !== 1) return <span role="status">{tr("网关尚未支持策略编辑")}</span>;
  const saved = data.devices.find((d) => d.mac.toUpperCase() === client.mac.toUpperCase());
  return (
    <PolicyForm
      key={client.mac}
      initial={saved ?? newDevicePolicy(client)}
      saved={saved}
      source={source}
      onOpenPolicy={onOpenPolicy}
      hideStatus={hideStatus}
    />
  );
}

function PolicyForm({
  initial,
  saved,
  source,
  onOpenPolicy,
  hideStatus = false,
}: {
  initial: DevicePolicyRecord;
  saved?: DevicePolicyRecord;
  source: PolicySource;
  onOpenPolicy?: (mac: string) => void;
  hideStatus?: boolean;
}) {
  const { data, failed, refresh } = source;
  const control = useControlStatus();
  const pause = deviceControl(control, initial.mac);
  const manualPause = !!pause && isPaused(pause.mode);
  const self =
    data?.operatorMac?.toUpperCase() === initial.mac.toUpperCase() ||
    control?.operator?.mac?.toUpperCase() === initial.mac.toUpperCase();
  const [edits, setEdits] = useState<DevicePolicyRecord | null>(null);
  const draft = edits ?? initial;
  const [busy, setBusy] = useState(false);
  const [note, setNote] = useState("");
  const [ticket, setTicket] = useState("");
  const [confirmDelete, setConfirmDelete] = useState(false);
  useDeferPageUpdate(!!edits || !!ticket || confirmDelete || busy);
  const [deadline, setDeadline] = useState(0);
  useEffect(() => {
    if (!ticket) return;
    const expire = () => {
      setTicket("");
      setNote(tr("确认已过期，请重新保存"));
    };
    const timer = window.setTimeout(expire, Math.max(0, deadline - Date.now()));
    return () => window.clearTimeout(timer);
  }, [ticket, deadline]);
  const mounted = useRef(true);
  useEffect(() => {
    mounted.current = true;
    return () => {
      mounted.current = false;
    };
  }, []);
  const rt = data?.runtime?.[draft.mac];
  const stale = !!edits && initial.updatedAt !== edits.updatedAt;
  const setDraft: React.Dispatch<React.SetStateAction<DevicePolicyRecord>> = (update) => {
    if (busy || ticket || confirmDelete || failed || !data?.armed || stale || self) return;
    setEdits((old) => (typeof update === "function" ? update(old ?? initial) : update));
    setTicket("");
    setNote("");
    setConfirmDelete(false);
  };
  const reset = () => {
    setEdits(null);
    setTicket("");
    setNote("");
    setConfirmDelete(false);
  };
  const update = async (action: "save" | "delete" | "override") => {
    if (busy) return;
    setBusy(true);
    setNote("");
    try {
      const rec = { ...draft, enabled: true };
      if (action === "save" && ticket && Date.now() >= deadline) {
        setTicket("");
        setNote(tr("确认已过期，请重新保存"));
        return;
      }
      if (action === "save" && !ticket) {
        const result = await prepareDevicePolicy(rec);
        if (result.ticket) {
          setEdits(draft);
          setDeadline(Date.now() + 59000);
          setTicket(result.ticket);
        } else setNote(result.error || tr("无法确认策略"));
        return;
      }
      const result = await (action === "delete"
        ? deleteDeviceControlPolicy(draft.mac, draft.updatedAt)
        : action === "override"
          ? extendDeviceControl30m(draft.mac, draft.name, draft.ip)
          : saveDeviceControlPolicy(rec, ticket));
      if (!mounted.current) return;
      setTicket("");
      setConfirmDelete(false);
      if (result.ok) {
        setEdits(null);
        setNote(result.kernelMessage || tr("已更新"));
        if (action === "override") void controlStore.refresh();
      } else setNote(result.error || tr("修改失败"));
      await refresh();
    } finally {
      setBusy(false);
    }
  };
  const locked = busy || failed || !data?.armed || stale || self;
  const renderRate = (key: "downMbps" | "upMbps", label: string) => (
    <details>
      <summary>
        <span>{label}</span>
        <span>{speed(draft[key])}</span>
      </summary>
      <div className="px-2 py-2">
        <UniFiSlider
          disabled={locked || !!ticket || confirmDelete}
          formatLabel={speed}
          ariaLabel={label}
          min={0}
          max={500}
          stops={SPEED_STOPS}
          value={draft[key]}
          onChange={(v) => setDraft({ ...draft, [key]: v })}
        />
      </div>
      <div className="dp-presets">
        {[0, 2, 10, 50, 100].map((v) => (
          <button
            type="button"
            key={v}
            aria-pressed={v === draft[key]}
            onClick={() => setDraft({ ...draft, [key]: v })}
          >
            {v ? v + "M" : tr("不限")}
          </button>
        ))}
      </div>
    </details>
  );
  return (
    <div className="dp-editor">
      {saved && !hideStatus && (
        <div className="dp-status">
          <span>{failed ? tr("状态未知") : policyState(data, saved)}</span>
          {rt?.usedBytes != null && <span>{tr("今日已用 {0} GB", (rt.usedBytes / 1e9).toFixed(2))}</span>}
        </div>
      )}
      {failed || stale ? (
        <button
          type="button"
          className="u5-btn"
          onClick={() => {
            reset();
            void refresh();
          }}
        >
          {stale ? tr("策略已变更，重新加载") : tr("读取失败，重试")}
        </button>
      ) : self && !onOpenPolicy ? (
        <p role="status">{tr("当前操作设备不可限制")}</p>
      ) : !data?.armed ? (
        <p role="alert">{tr("网关未开放策略写入")}</p>
      ) : data.error ? (
        <p role="alert">{data.error}</p>
      ) : null}
      <fieldset disabled={locked || !!ticket || confirmDelete} className="min-w-0">
        {renderRate("upMbps", tr("上传限速"))}
        {renderRate("downMbps", tr("下载限速"))}
        <details>
          <summary>
            <span>{tr("定时断网")}</span>
            <span>
              {draft.scheduleEnabled && !draft.weeklyMask?.length
                ? tr("自定义时段")
                : hours(draft)
                  ? tr("每周 {0} 小时", hours(draft))
                  : tr("关闭##状态")}
            </span>
          </summary>
          <WeeklySchedule draft={draft} setDraft={setDraft} />
        </details>
        <details>
          <summary>
            <span>{tr("每日流量配额")}</span>
            <span>{quota(draft.dailyQuotaGb)}</span>
          </summary>
          <div className="px-2 pt-2 pb-3">
            <UniFiSlider
              disabled={locked || !!ticket || confirmDelete}
              ariaLabel={tr("每日流量配额")}
              min={0}
              max={50}
              stops={QUOTA_STOPS}
              value={draft.dailyQuotaGb}
              formatLabel={quota}
              onChange={(v) => setDraft({ ...draft, dailyQuotaGb: v })}
            />
          </div>
          <div className="dp-presets">
            {(["throttle_1m", "block"] as const).map((a) => (
              <button
                type="button"
                key={a}
                disabled={draft.dailyQuotaGb === 0}
                className="disabled:opacity-50"
                aria-pressed={draft.dailyQuotaGb > 0 && draft.quotaAction === a}
                onClick={() => setDraft({ ...draft, quotaAction: a })}
              >
                {a === "block" ? tr("超额断外网") : tr("超额降至 1 Mbps")}
              </button>
            ))}
          </div>
        </details>
      </fieldset>
      {note && <p role="status">{note}</p>}
      {ticket && (
        <p role="alert">
          {draft.name || draft.mac} / {policySummary(draft)}
        </p>
      )}
      {confirmDelete && <p role="alert">{tr("清除 {0} 的设备策略？将移除限速、排期和配额。{1}", draft.name || draft.mac, policySummary(draft))}</p>}
      <div className="dp-actions">
        {onOpenPolicy && (
          <button
            type="button"
            className="mr-auto min-h-9 text-[length:var(--u5-fs-sm)] font-medium text-[var(--u5-blue)] disabled:opacity-50"
            disabled={busy || !!edits || !!ticket || confirmDelete}
            onClick={() => onOpenPolicy(initial.mac)}
          >
            {tr("完整管控 →")}
          </button>
        )}
        {ticket || edits || confirmDelete ? (
          <button type="button" className="u5-btn u5-btn-secondary" disabled={busy} onClick={reset}>
            {tr("取消")}
          </button>
        ) : (
          <>
            {(saved?.enabled || manualPause) && (
              <button type="button" className="u5-btn u5-btn-secondary" disabled={locked} onClick={() => void update("override")}>
                {tr("放行 30 分钟")}
              </button>
            )}
          </>
        )}
        {confirmDelete ? (
          <button
            type="button"
            className="u5-btn u5-btn-danger"
            disabled={busy || failed || stale || self}
            onClick={() => void update("delete")}
          >
            {tr("确认清除")}
          </button>
        ) : (
          <>
            {(edits || rt?.legacy || (saved && !saved.enabled)) && (
              <button
                type="button"
                disabled={locked}
                className="u5-btn u5-btn-primary"
                onClick={() => void update("save")}
              >
                {busy ? tr("处理中") : ticket ? tr("确认应用") : tr("保存策略")}
              </button>
            )}
            {saved && !ticket && !edits && (
              <button
                type="button"
                className="u5-btn u5-btn-danger border-t border-[var(--u5-bad)]/30"
                disabled={busy || failed || self}
                onClick={() => { setEdits(draft); setConfirmDelete(true); }}
              >
                {tr("清除策略")}
              </button>
            )}
          </>
        )}
      </div>
    </div>
  );
}
