import { tr } from "../../i18n/index.ts";
import { useMemo, useState, type FormEvent, type ReactNode } from "react";
import { useDeferPageUpdate } from "../../engine/pageUpdate.ts";
import { IconPlus as Plus, IconTrash as Trash2 } from "../../components/v5/KubaiIcons";
import { mutateZoneFirewall, type ZoneFirewallRule } from "../../engine/policy6Api";
import { ToggleSwitch } from "../../components/ui/Primitives";
import { OutlineSeg, UniFiSelect } from "../../components/v5/UniFiPrimitives";
import {
  ZONES,
  displayProtoPort,
  displayZoneRuleName,
  noticeClass,
  summarizeCell,
  zoneActionBadgeClass,
  zoneActionLabel,
  zoneShortZh,
  zoneState,
  zoneStatusBadgeClass,
  zoneStatusTone,
  type PolicyNotice,
} from "./policyHelpers";

type ZoneId = ZoneFirewallRule["srcZone"];

function cellBadgeCls(tone: ReturnType<typeof summarizeCell>["tone"]): string {
  if (tone === "block") return "bg-[var(--u5-bad-soft)] text-[var(--u5-bad)]";
  if (tone === "warn") return "bg-[var(--u5-warn-soft)] text-[var(--u5-warn)]";
  if (tone === "limit") return "bg-[var(--u5-blue-soft)] text-[var(--u5-blue)]";
  if (tone === "allow") return "bg-[var(--u5-ok-soft)] text-[var(--u5-ok)]";
  return "bg-[var(--u5-subtle)] text-[var(--u5-ink-2)]";
}

function cellDisplayTitle(info: ReturnType<typeof summarizeCell>): string {
  if (info.partial && info.tone !== "block") return tr("部分下发");
  return info.title;
}

function mobileHeaderBadgeLabel(info: ReturnType<typeof summarizeCell>): string | null {
  if (info.tone === "default" || info.tone === "diag") return null;
  if (info.partial && info.tone !== "block" && info.appliedCount != null && info.activeCount != null) {
    return tr("部分下发 {0}/{1}", info.appliedCount, info.activeCount);
  }
  return cellDisplayTitle(info);
}

function ZoneMatrixMobile({
  mobilePolicyNav,
  zoneRules,
  iotCount,
  selectedSrc,
  selectedDst,
  onSelectPair,
  zoneNotice,
  busyZone,
  onToggleRule,
}: {
  mobilePolicyNav: ReactNode;
  zoneRules: ZoneFirewallRule[];
  iotCount: number;
  selectedSrc: ZoneId | null;
  selectedDst: ZoneId | null;
  onSelectPair: (src: ZoneId | null, dst: ZoneId | null) => void;
  zoneNotice: PolicyNotice | null;
  busyZone: boolean;
  onToggleRule: (rule: ZoneFirewallRule) => void;
}) {
  const mobileSrc = selectedSrc ?? "iot";
  const mobileDst = selectedDst ?? (mobileSrc === "internal" ? "external" : "internal");
  const mobileRules = zoneRules.filter((r) => r.srcZone === mobileSrc && r.dstZone === mobileDst);
  const activeInfo = summarizeCell(mobileSrc, mobileDst, zoneRules);
  const activeHeaderBadge = mobileHeaderBadgeLabel(activeInfo);
  const otherTargets = ZONES.filter((z) => z.id !== mobileSrc);

  return (
    <div className="flex flex-col gap-4 px-4 py-4">
      {mobilePolicyNav}
      <OutlineSeg
        value={mobileSrc}
        onChange={(id) => {
          const nextDst = id === mobileDst ? (id === "internal" ? "external" : "internal") : selectedDst ?? mobileDst;
          onSelectPair(id, nextDst);
        }}
        options={ZONES.map((z) => ({ id: z.id, label: z.id === "iot" && iotCount > 0 ? `${z.zh} (${iotCount})` : z.zh }))}
      />

      {zoneNotice && (
        <div className={`rounded-[var(--u5-r-panel)] px-3 py-2 text-[length:var(--u5-fs-sm)] font-medium ${noticeClass(zoneNotice.tone)}`}>
          {zoneNotice.text}
        </div>
      )}

      <div className="u5-m-card overflow-hidden">
        <div className="flex items-center justify-between gap-2 border-b border-[var(--u5-hairline)] px-4 py-3">
          <div className="flex min-w-0 items-baseline gap-2">
            <span className="truncate text-[length:var(--u5-fs-base)] font-semibold text-[var(--u5-ink)]">
              {zoneShortZh(mobileSrc)} → {zoneShortZh(mobileDst)}
            </span>
            <span className="u5-mono shrink-0 text-[length:var(--u5-fs-xs)] font-medium text-[var(--u5-ink-3)]">
              {tr("{0} 条规则", mobileRules.length)}
            </span>
          </div>
          {activeHeaderBadge && (
            <span
              className={`u5-badge shrink-0 rounded-[var(--u5-r-xs)] px-2 py-0.5 text-[length:var(--u5-fs-xs)] font-medium ${cellBadgeCls(activeInfo.tone)}`}
            >
              {activeHeaderBadge}
            </span>
          )}
        </div>
        <div className="divide-y divide-[var(--u5-hairline)]">
          {mobileRules.length === 0 ? (
            <div className="px-4 py-4 text-center text-[length:var(--u5-fs-sm)] text-[var(--u5-ink-3)]">{tr("按默认策略")}</div>
          ) : (
            mobileRules.map((r) => {
              const ruleName = displayZoneRuleName(r);
              return (
                <div key={r.id} className="flex items-center justify-between gap-2 px-4 py-3">
                  <div className="min-w-0">
                    <div className="text-[length:var(--u5-fs-base)] font-medium text-[var(--u5-ink)]">{ruleName}</div>
                    <div className="mt-1 flex flex-wrap items-center gap-1.5">
                      <span
                        className={`u5-badge rounded-[var(--u5-r-xs)] px-1.5 py-0.5 text-[length:var(--u5-fs-xs)] font-medium ${zoneActionBadgeClass(r.action)}`}
                      >
                        {zoneActionLabel(r.action)}
                      </span>
                      <span
                        className={`u5-badge rounded-[var(--u5-r-xs)] px-1.5 py-0.5 text-[length:var(--u5-fs-xs)] font-medium ${zoneStatusBadgeClass(zoneStatusTone(r))}`}
                      >
                        {zoneState(r)}
                      </span>
                      <span className="u5-mono text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">{displayProtoPort(r)}</span>
                    </div>
                  </div>
                  <ToggleSwitch
                    checked={r.enabled}
                    disabled={busyZone}
                    ariaLabel={tr("{0} 配置，{1}", ruleName, zoneState(r))}
                    onChange={() => onToggleRule(r)}
                  />
                </div>
              );
            })
          )}
        </div>
      </div>

      <div className="u5-m-card divide-y divide-[var(--u5-hairline)] overflow-hidden">
        {otherTargets
          .filter((z) => z.id !== mobileDst)
          .map((dst) => {
            const info = summarizeCell(mobileSrc, dst.id, zoneRules);
            const title = cellDisplayTitle(info);
            return (
              <button
                key={dst.id}
                type="button"
                onClick={() => onSelectPair(mobileSrc, dst.id)}
                className="flex w-full items-center justify-between px-4 py-3 text-left active:bg-[var(--u5-hover)]"
              >
                <div>
                  <div className="text-[length:var(--u5-fs-base)] font-medium text-[var(--u5-ink)]">
                    {zoneShortZh(mobileSrc)} → {dst.zh}
                  </div>
                  <div className="text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">{info.sub}</div>
                </div>
                <span
                  className={`u5-badge rounded-[var(--u5-r-xs)] px-2 py-0.5 text-[length:var(--u5-fs-xs)] font-medium ${cellBadgeCls(info.tone)}`}
                >
                  {title}
                </span>
              </button>
            );
          })}
      </div>
    </div>
  );
}

function ZoneRuleTable({
  pairRules,
  hasSelectedPair,
  selectedSrc,
  selectedDst,
  busyZone,
  onClearPair,
  onOpenAdd,
  onDeleteRule,
  onToggleRule,
}: {
  pairRules: ZoneFirewallRule[];
  hasSelectedPair: boolean;
  selectedSrc: ZoneId | null;
  selectedDst: ZoneId | null;
  busyZone: boolean;
  onClearPair: () => void;
  onOpenAdd: () => void;
  onDeleteRule: (id: string) => void;
  onToggleRule: (rule: ZoneFirewallRule) => void;
}) {
  return (
    <section className="flex flex-col gap-2 border-t border-[var(--u5-hairline)] pt-4">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <div className="flex items-center gap-2.5">
          <span className="text-[length:var(--u5-fs-base)] font-semibold text-[var(--u5-ink)]">
            {hasSelectedPair && selectedSrc && selectedDst
              ? tr("已选策略组: {0} → {1}", zoneShortZh(selectedSrc), zoneShortZh(selectedDst))
              : tr("全部区域规则 ({0} 条)", pairRules.length)}
          </span>
          {hasSelectedPair && (
            <button
              type="button"
              onClick={onClearPair}
              className="text-[length:var(--u5-fs-sm)] font-medium text-[var(--u5-blue)] hover:underline"
            >
              {tr("取消选择")}
            </button>
          )}
        </div>
        {hasSelectedPair && (
          <button type="button" onClick={onOpenAdd} className="u5-btn u5-btn-secondary">
            {tr("为此域对新增规则")}
          </button>
        )}
      </div>
      <table className="u5-table">
        <thead>
          <tr>
            <th>{tr("规则名称")}</th>
            {!hasSelectedPair && <th>{tr("域对方向")}</th>}
            <th>{tr("动作")}</th>
            <th>{tr("协议与端口")}</th>
            <th>{tr("状态")}</th>
            <th className="text-right">{tr("开关")}</th>
          </tr>
        </thead>
        <tbody>
          {pairRules.length === 0 ? (
            <tr>
              <td colSpan={hasSelectedPair ? 5 : 6} className="py-6 text-center text-[length:var(--u5-fs-sm)] text-[var(--u5-ink-3)]">
                {tr("按默认策略转发")}
              </td>
            </tr>
          ) : (
            pairRules.map((r) => {
              const ruleName = displayZoneRuleName(r);
              return (
                <tr key={r.id}>
                  <td className="font-medium text-[var(--u5-ink)]">{ruleName}</td>
                  {!hasSelectedPair && (
                    <td className="u5-mono text-[length:var(--u5-fs-sm)] text-[var(--u5-ink-2)]">
                      {zoneShortZh(r.srcZone)} → {zoneShortZh(r.dstZone)}
                    </td>
                  )}
                  <td>
                    <span
                      className={`u5-badge rounded-[var(--u5-r-xs)] px-2 py-0.5 text-[length:var(--u5-fs-xs)] font-medium ${zoneActionBadgeClass(r.action)}`}
                    >
                      {zoneActionLabel(r.action)}
                    </span>
                  </td>
                  <td className="u5-mono text-[length:var(--u5-fs-sm)] text-[var(--u5-ink-2)]">{displayProtoPort(r)}</td>
                  <td>
                    <span
                      className={`u5-badge rounded-[var(--u5-r-xs)] px-2 py-0.5 text-[length:var(--u5-fs-xs)] font-medium ${zoneStatusBadgeClass(zoneStatusTone(r))}`}
                    >
                      {zoneState(r)}
                    </span>
                  </td>
                  <td className="text-right">
                    <div className="inline-flex items-center gap-2">
                      {!r.builtin && (
                        <button
                          type="button"
                          onClick={() => onDeleteRule(r.id)}
                          className="inline-flex h-6 w-6 items-center justify-center rounded text-[var(--u5-ink-3)] hover:bg-[var(--u5-bad-soft)] hover:text-[var(--u5-bad)]"
                          title={tr("删除规则")}
                        >
                          <Trash2 size={13} />
                        </button>
                      )}
                      <ToggleSwitch
                        checked={r.enabled}
                        disabled={busyZone}
                        ariaLabel={tr("{0} 配置，{1}", ruleName, zoneState(r))}
                        onChange={() => onToggleRule(r)}
                      />
                    </div>
                  </td>
                </tr>
              );
            })
          )}
        </tbody>
      </table>
    </section>
  );
}

interface ZoneMatrixTabProps {
  compact: boolean;
  mobilePolicyNav: ReactNode;
  zoneRules: ZoneFirewallRule[];
  iotCount: number;
  onZoneRulesChange: (rules: ZoneFirewallRule[]) => void;
}

export function ZoneMatrixTab({
  compact,
  mobilePolicyNav,
  zoneRules,
  iotCount,
  onZoneRulesChange,
}: ZoneMatrixTabProps) {
  const [selectedPair, setSelectedPair] = useState<{ src: ZoneId | null; dst: ZoneId | null }>({
    src: null,
    dst: null,
  });
  const [zoneNotice, setZoneNotice] = useState<PolicyNotice | null>(null);
  const [busyZone, setBusyZone] = useState(false);
  const [showAddZone, setShowAddZone] = useState(false);
  const [draft, setDraft] = useState<{ name: string; action: ZoneFirewallRule["action"]; protoPort: string }>({
    name: "",
    action: "block",
    protoPort: "ALL",
  });
  useDeferPageUpdate(showAddZone || busyZone);

  const hasSelectedPair = selectedPair.src !== null && selectedPair.dst !== null;
  const pairRules = useMemo(
    () =>
      hasSelectedPair
        ? zoneRules.filter((r) => r.srcZone === selectedPair.src && r.dstZone === selectedPair.dst)
        : zoneRules,
    [zoneRules, selectedPair, hasSelectedPair],
  );

  const handleToggleZoneRule = async (rule: ZoneFirewallRule) => {
    if (busyZone) return;
    setBusyZone(true);
    try {
      const res = await mutateZoneFirewall({ action: "toggle", id: rule.id, enabled: !rule.enabled });
      if (res.ok && res.rules) {
        onZoneRulesChange(res.rules);
        setZoneNotice({ tone: res.nftApplied ? "ok" : "warn", text: res.nftMessage || tr("已保存，请核对下发状态") });
      } else {
        setZoneNotice({ tone: "err", text: res.error || tr("更新失败") });
      }
    } finally {
      setBusyZone(false);
    }
  };

  const handleAddZoneRule = async (e: FormEvent) => {
    e.preventDefault();
    if (!draft.name.trim() || busyZone) return;
    setBusyZone(true);
    try {
      const res = await mutateZoneFirewall({
        action: "add",
        rule: {
          srcZone: selectedPair.src ?? "iot",
          dstZone: selectedPair.dst ?? "internal",
          name: draft.name.trim(),
          action: draft.action,
          protoPort: draft.protoPort.trim() || "ALL",
        },
      });
      if (res.ok && res.rules) {
        onZoneRulesChange(res.rules);
        setDraft((prev) => ({ ...prev, name: "", protoPort: "ALL" }));
        setShowAddZone(false);
        setZoneNotice({ tone: res.nftApplied ? "ok" : "warn", text: res.nftMessage || tr("已保存，请核对下发状态") });
      } else {
        setZoneNotice({ tone: "err", text: res.error || tr("新增失败") });
      }
    } finally {
      setBusyZone(false);
    }
  };

  const handleDeleteZoneRule = async (id: string) => {
    if (busyZone) return;
    setBusyZone(true);
    try {
      const res = await mutateZoneFirewall({ action: "delete", id });
      if (res.ok && res.rules) {
        onZoneRulesChange(res.rules);
        setZoneNotice({ tone: res.nftApplied ? "ok" : "warn", text: res.nftMessage || tr("已删除自定义规则") });
      } else {
        setZoneNotice({ tone: "err", text: res.error || tr("删除失败") });
      }
    } finally {
      setBusyZone(false);
    }
  };

  if (compact) {
    return (
      <ZoneMatrixMobile
        mobilePolicyNav={mobilePolicyNav}
        zoneRules={zoneRules}
        iotCount={iotCount}
        selectedSrc={selectedPair.src}
        selectedDst={selectedPair.dst}
        onSelectPair={(src, dst) => setSelectedPair({ src, dst })}
        zoneNotice={zoneNotice}
        busyZone={busyZone}
        onToggleRule={(r) => void handleToggleZoneRule(r)}
      />
    );
  }

  return (
    <div className="u5-page">
      {mobilePolicyNav}
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div className="flex items-center gap-3">
          <span className="text-[length:var(--u5-fs-lg)] font-semibold text-[var(--u5-ink)]">{tr("安全域防火墙矩阵")}</span>
          <span className="u5-mono text-[length:var(--u5-fs-sm)] text-[var(--u5-ink-3)]">
            {tr("已标记 IoT {0} 台", iotCount)}
          </span>
          {zoneNotice && (
            <span className={`rounded-[var(--u5-r-xs)] px-2.5 py-1 text-[length:var(--u5-fs-sm)] font-medium ${noticeClass(zoneNotice.tone)}`}>
              {zoneNotice.text}
            </span>
          )}
        </div>
        <div className="flex flex-wrap items-center gap-x-4 gap-y-2 text-[length:var(--u5-fs-sm)] text-[var(--u5-ink-2)]">
          <span className="inline-flex items-center gap-1.5">
            <span className="h-2.5 w-2.5 rounded-[var(--u5-r-xs)] border border-[var(--u5-ok)]/40 bg-[var(--u5-ok-soft)]" />
            {tr("允许通行")}
          </span>
          <span className="inline-flex items-center gap-1.5">
            <span className="h-2.5 w-2.5 rounded-[var(--u5-r-xs)] border border-[var(--u5-warn)]/40 bg-[var(--u5-warn-soft)]" />
            {tr("部分下发 / 待核实")}
          </span>
          <span className="inline-flex items-center gap-1.5">
            <span className="h-2.5 w-2.5 rounded-[var(--u5-r-xs)] border border-[var(--u5-blue)]/40 bg-[var(--u5-blue-soft)]" />
            {tr("端口限制")}
          </span>
          <span className="inline-flex items-center gap-1.5">
            <span className="h-2.5 w-2.5 rounded-[var(--u5-r-xs)] border border-[var(--u5-bad)]/40 bg-[var(--u5-bad-soft)]" />
            {tr("隔离拦截")}
          </span>
          <button type="button" onClick={() => setShowAddZone((v) => !v)} className="u5-btn u5-btn-primary">
            <Plus size={14} />
            <span>{tr("新增区域规则")}</span>
          </button>
        </div>
      </div>

      <div className="shrink-0 overflow-x-auto">
        <table className="w-full table-fixed border-separate border-spacing-1.5">
          <colgroup>
            <col style={{ width: "160px" }} />
            {ZONES.map((z) => (
              <col key={z.id} />
            ))}
          </colgroup>
          <thead>
            <tr>
              <th className="px-2 py-2 text-left text-[length:var(--u5-fs-sm)] font-medium text-[var(--u5-ink-3)]">{tr("源区域 ↓ / 目标 →")}</th>
              {ZONES.map((z) => (
                <th
                  key={z.id}
                  className="rounded-[var(--u5-r-sm)] bg-[var(--u5-subtle)] px-2.5 py-2 text-center text-[length:var(--u5-fs-sm)] font-semibold text-[var(--u5-ink-2)]"
                >
                  {z.label}
                </th>
              ))}
            </tr>
          </thead>
          <tbody>
            {ZONES.map((src) => (
              <tr key={src.id}>
                <th className="rounded-[var(--u5-r-sm)] bg-[var(--u5-subtle)] px-3 py-1.5 text-left">
                  <div className="text-[length:var(--u5-fs-sm)] font-semibold text-[var(--u5-ink)]">{src.label}</div>
                  <div className="text-[length:var(--u5-fs-xs)] font-normal text-[var(--u5-ink-3)]">{src.sub}</div>
                </th>
                {ZONES.map((dst) => {
                  const info = summarizeCell(src.id, dst.id, zoneRules);
                  const displayTitle = cellDisplayTitle(info);
                  const isSel = selectedPair.src === src.id && selectedPair.dst === dst.id;
                  const cellCls =
                    info.tone === "block"
                      ? "bg-[var(--u5-bad-soft)] border-[var(--u5-bad)]/25 text-[var(--u5-bad)]"
                      : info.tone === "warn"
                        ? "bg-[var(--u5-warn-soft)] border-[var(--u5-warn)]/30 text-[var(--u5-warn)]"
                        : info.tone === "limit"
                          ? "bg-[var(--u5-blue-soft)] border-[var(--u5-blue)]/25 text-[var(--u5-blue)]"
                          : info.tone === "allow"
                            ? "bg-[var(--u5-ok-soft)] border-[var(--u5-ok)]/25 text-[var(--u5-ok)]"
                            : info.tone === "default"
                              ? "bg-[var(--u5-surface)] border-[var(--u5-hairline)] text-[var(--u5-ink-2)]"
                              : "bg-[var(--u5-subtle)]/70 border-[var(--u5-hairline)] text-[var(--u5-ink-3)]";
                  return (
                    <td key={dst.id} className="p-0">
                      <button
                        type="button"
                        onClick={() =>
                          setSelectedPair(isSel ? { src: null, dst: null } : { src: src.id, dst: dst.id })
                        }
                        title={
                          info.tone === "diag"
                            ? tr("同域互通 / 默认放行")
                            : isSel
                              ? tr("再次点击取消选择，查看全部区域规则")
                              : tr("查看 {0} → {1} 规则", src.zh, dst.zh)
                        }
                        className={`flex h-11 w-full flex-col items-center justify-center rounded-[var(--u5-r-sm)] border px-2 text-center transition ${cellCls} ${
                          isSel ? "ring-2 ring-[var(--u5-blue)] ring-offset-1" : "hover:brightness-97"
                        }`}
                      >
                        {info.tone === "diag" ? (
                          <span className="text-[length:var(--u5-fs-xs)] font-normal text-[var(--u5-ink-3)]">—</span>
                        ) : (
                          <>
                            <span className="text-[length:var(--u5-fs-sm)] font-semibold leading-tight">{displayTitle}</span>
                            <span className="mt-0.5 text-[length:var(--u5-fs-xs)] leading-none text-[var(--u5-ink-3)]">{info.sub}</span>
                          </>
                        )}
                      </button>
                    </td>
                  );
                })}
              </tr>
            ))}
          </tbody>
        </table>
      </div>

      {showAddZone && (
        <form
          onSubmit={(e) => void handleAddZoneRule(e)}
          className="flex flex-wrap items-center gap-2.5 rounded-[var(--u5-r-panel)] bg-[var(--u5-subtle)] p-3"
        >
          <span className="text-[length:var(--u5-fs-sm)] font-semibold text-[var(--u5-ink)]">
            {zoneShortZh(selectedPair.src ?? "iot")} → {zoneShortZh(selectedPair.dst ?? "internal")}
          </span>
          <input
            type="text"
            value={draft.name}
            onChange={(e) => setDraft((prev) => ({ ...prev, name: e.target.value }))}
            placeholder={tr("规则名称，如 禁止 IoT 访问 NAS")}
            className="u5-input !w-auto min-w-[220px] flex-1"
          />
          <UniFiSelect
            value={draft.action}
            onChange={(action) => setDraft((prev) => ({ ...prev, action }))}
            ariaLabel={tr("规则动作")}
            className="w-[110px]"
            options={[
              { value: "block", label: tr("隔离拦截") },
              { value: "limit", label: tr("端口限制") },
              { value: "allow", label: tr("允许通行") },
            ]}
          />
          <input
            type="text"
            value={draft.protoPort}
            onChange={(e) => setDraft((prev) => ({ ...prev, protoPort: e.target.value }))}
            placeholder={tr("协议/端口 (如 TCP 443)")}
            className="u5-input u5-mono !w-40"
          />
          <button type="submit" className="u5-btn u5-btn-primary">
            {tr("保存规则")}
          </button>
          <button type="button" onClick={() => setShowAddZone(false)} className="u5-btn u5-btn-secondary">
            {tr("取消")}
          </button>
        </form>
      )}

      <ZoneRuleTable
        pairRules={pairRules}
        hasSelectedPair={hasSelectedPair}
        selectedSrc={selectedPair.src}
        selectedDst={selectedPair.dst}
        busyZone={busyZone}
        onClearPair={() => setSelectedPair({ src: null, dst: null })}
        onOpenAdd={() => setShowAddZone(true)}
        onDeleteRule={(id) => void handleDeleteZoneRule(id)}
        onToggleRule={(r) => void handleToggleZoneRule(r)}
      />
    </div>
  );
}
