import { useMemo, useState } from "react";
import {
  IconChevronDown,
  IconChevronRight,
  IconCircleCheck,
  IconCircleX,
  IconPlus,
  IconRefresh,
  IconSearch,
  IconTrash,
  IconTriangleAlert,
  IconUpload,
  IconWifi,
  IconX,
} from "../../components/v5/KubaiIcons";
import { InstrumentPanel } from "../../components/v5/UniFiPrimitives";
import { tr } from "../../i18n/index.ts";
import type { MobileShadowrocketResponse, MobileShadowrocketVerifyItem } from "../../engine/api/controlPlaneApi";

function statusMeta(status: MobileShadowrocketVerifyItem["status"]) {
  if (status === "pass") {
    return {
      label: tr("通过"),
      textCls: "text-[var(--u5-ok)]",
      badgeCls: "bg-[color-mix(in_srgb,var(--u5-ok)_12%,transparent)] text-[var(--u5-ok)]",
      Icon: IconCircleCheck,
    };
  }
  if (status === "warn") {
    return {
      label: tr("提示"),
      textCls: "text-[var(--u5-warn)]",
      badgeCls: "bg-[color-mix(in_srgb,var(--u5-warn)_14%,transparent)] text-[var(--u5-warn)]",
      Icon: IconTriangleAlert,
    };
  }
  return {
    label: tr("异常"),
    textCls: "text-[var(--u5-bad)]",
    badgeCls: "bg-[color-mix(in_srgb,var(--u5-bad)_12%,transparent)] text-[var(--u5-bad)]",
    Icon: IconCircleX,
  };
}

export function MobileVerificationPanel({
  verifyReport,
  verifying,
  expandedChecks,
  onToggleCheck,
  onVerify,
}: {
  verifyReport: MobileShadowrocketResponse["verification"];
  verifying: boolean;
  expandedChecks: Record<string, boolean>;
  onToggleCheck: (id: string) => void;
  onVerify: () => void;
}) {
  return (
    <InstrumentPanel
      title={tr("分流配置功能验收")}
      subtitle={
        verifyReport
          ? tr("上次验收 {0} · 覆盖静态规则审计、4 条 jsDelivr 国内规则集、私有 DERP、AGY 入口与 Wi-Fi 端口", fmtClock(verifyReport.checkedAt))
          : tr("点击「运行功能验收」实测国内规则集 CDN、私有 CN2 GIA DERP、AGY 出口与配置兼容性")
      }
      actions={
        <div className="flex items-center gap-2">
          {verifyReport && (
            <span className={`u5-mono rounded-full px-2.5 py-0.5 text-[length:var(--u5-fs-xs)] font-medium ${verifyReport.allPass ? "bg-[color-mix(in_srgb,var(--u5-ok)_12%,transparent)] text-[var(--u5-ok)]" : "bg-[color-mix(in_srgb,var(--u5-bad)_12%,transparent)] text-[var(--u5-bad)]"}`}>
              {tr("通过 {0} · 提示 {1} · 异常 {2}", verifyReport.passed, verifyReport.warned, verifyReport.failed)}
            </span>
          )}
          <button type="button" disabled={verifying} onClick={onVerify} className="u5-btn u5-btn-secondary">
            <IconRefresh size={13} className={verifying ? "animate-spin" : ""} />
            <span>{verifying ? tr("探测中…") : tr("立即验收")}</span>
          </button>
        </div>
      }
    >
      {!verifyReport ? (
        <div className="grid grid-cols-1 gap-2 py-2 sm:grid-cols-2 lg:grid-cols-4">
          {[
            { title: tr("1. 静态配置审计"), desc: tr("原生 DNS / 策略组正则 / QUIC 拦截") },
            { title: tr("2. 国内规则集 CDN"), desc: tr("实测 4 条 jsDelivr 规则直连可达性") },
            { title: tr("3. 私有 DERP & AGY"), desc: tr("实测 CN2 GIA DERP 与 AGY 入口") },
            { title: tr("4. iPhone Wi-Fi 端口"), desc: tr("校验已装版本与重复副本治理") },
          ].map((step) => (
            <div key={step.title} className="rounded-[var(--u5-r-sm)] border border-[var(--u5-hairline)] bg-[var(--u5-canvas)] px-3 py-2.5">
              <div className="font-medium text-[var(--u5-ink)]">{step.title}</div>
              <div className="mt-0.5 text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">{step.desc}</div>
            </div>
          ))}
        </div>
      ) : (
        <div className="flex flex-col divide-y divide-[var(--u5-hairline)]">
          {verifyReport.checks.map((item) => {
            const meta = statusMeta(item.status);
            const open = !!expandedChecks[item.id];
            return (
              <div key={item.id} className="py-2 first:pt-0 last:pb-0">
                <button type="button" onClick={() => onToggleCheck(item.id)} className="flex w-full items-center justify-between gap-3 text-left">
                  <div className="flex min-w-0 items-center gap-2.5">
                    <meta.Icon size={15} className={`shrink-0 ${meta.textCls}`} />
                    <div className="min-w-0">
                      <div className="truncate text-[length:var(--u5-fs-sm)] font-medium text-[var(--u5-ink)]">{item.label}</div>
                      <div className="truncate text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-2)]">{item.detail}</div>
                    </div>
                  </div>
                  <div className="flex shrink-0 items-center gap-2">
                    {typeof item.latencyMs === "number" && item.latencyMs > 0 && <span className="u5-mono text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">{item.latencyMs}ms</span>}
                    <span className={`rounded px-1.5 py-0.5 text-[11px] font-medium ${meta.badgeCls}`}>{meta.label}</span>
                    {item.target && (open ? <IconChevronDown size={13} className="text-[var(--u5-ink-3)]" /> : <IconChevronRight size={13} className="text-[var(--u5-ink-3)]" />)}
                  </div>
                </button>
                {open && item.target && (
                  <div className="u5-mono mt-1.5 ml-6 rounded bg-[var(--u5-canvas)] px-2.5 py-1.5 text-[11px] break-all text-[var(--u5-ink-3)]">
                    {item.target}{item.httpCode ? `  ·  HTTP ${item.httpCode}` : ""}
                  </div>
                )}
              </div>
            );
          })}
        </div>
      )}
    </InstrumentPanel>
  );
}

export function fmtSize(bytes: number): string {
  if (!Number.isFinite(bytes) || bytes <= 0) return "0 B";
  if (bytes >= 1024 * 1024) return `${(bytes / (1024 * 1024)).toFixed(1)} MB`;
  if (bytes >= 1024) return `${(bytes / 1024).toFixed(1)} KB`;
  return `${bytes} B`;
}

export function fmtClock(ms?: number): string {
  if (!ms || !Number.isFinite(ms)) return "—";
  const d = new Date(ms);
  const pad = (n: number) => String(n).padStart(2, "0");
  return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())} ${pad(d.getHours())}:${pad(d.getMinutes())}`;
}

export function WifiPushConsolePanel({
  data,
  phoneHost,
  onPhoneHostChange,
  loading,
  verifying,
  busyOp,
  onProbe,
  onPushWifi,
  onCleanDups,
}: {
  data: MobileShadowrocketResponse | null;
  phoneHost: string;
  onPhoneHostChange: (v: string) => void;
  loading: boolean;
  verifying: boolean;
  busyOp: string | null;
  onProbe: () => void;
  onPushWifi: () => void;
  onCleanDups: () => void;
}) {
  const wifi = data?.wifi;
  return (
    <InstrumentPanel
      title={tr("iPhone Wi-Fi 一键推送")}
      subtitle={
        data?.phoneName
          ? tr("目标终端：{0} · 推送后自动清理同名旧副本", data.phoneName)
          : tr("局域网直传 Shadowrocket 配置并自动去重")
      }
      actions={
        <span
          className={`inline-flex items-center gap-1.5 rounded-full px-2.5 py-0.5 text-[length:var(--u5-fs-xs)] font-medium ${
            wifi?.reachable
              ? "bg-[color-mix(in_srgb,var(--u5-ok)_12%,transparent)] text-[var(--u5-ok)]"
              : "bg-[var(--u5-canvas)] text-[var(--u5-ink-3)]"
          }`}
        >
          <IconWifi size={12} />
          <span>{wifi?.reachable ? tr("Wi-Fi 上传在线") : tr("上传端口未开")}</span>
        </span>
      }
    >
      <div className="flex flex-col gap-3">
        <div className="flex flex-wrap items-center gap-2">
          <input
            type="text"
            value={phoneHost}
            onChange={(e) => onPhoneHostChange(e.target.value)}
            placeholder={data?.defaultPhoneHost || "192.168.x.x:8080"}
            aria-label={tr("iPhone Wi-Fi 上传地址")}
            className="u5-mono min-w-[200px] flex-1 rounded-[var(--u5-r-sm)] border border-[var(--u5-hairline)] bg-[var(--u5-canvas)] px-3 py-1.5 text-[length:var(--u5-fs-sm)] text-[var(--u5-ink)] outline-none focus:border-[var(--u5-blue)]"
          />
          <button
            type="button"
            disabled={loading || verifying}
            onClick={onProbe}
            className="u5-btn u5-btn-secondary"
          >
            <IconRefresh size={13} />
            <span>{tr("探测端口")}</span>
          </button>
          <button
            type="button"
            disabled={busyOp !== null || !wifi?.reachable}
            onClick={onPushWifi}
            className="u5-btn u5-btn-primary"
          >
            <IconUpload size={13} variant="fill" />
            <span>{busyOp === "push_wifi" ? tr("推送中…") : tr("推送配置到手机")}</span>
          </button>
          {wifi && wifi.duplicateTargets > 0 && (
            <button
              type="button"
              disabled={busyOp !== null}
              onClick={onCleanDups}
              className="u5-btn u5-btn-secondary"
            >
              <IconTrash size={13} />
              <span>{tr("清理 {0} 个重复副本", wifi.duplicateTargets)}</span>
            </button>
          )}
        </div>

        {!wifi?.reachable ? (
          <div className="rounded-[var(--u5-r-sm)] border border-[var(--u5-hairline)] bg-[var(--u5-canvas)] px-3.5 py-2.5 text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-2)]">
            <div className="font-medium text-[var(--u5-ink)]">
              {wifi?.hint || tr("请在 iPhone Shadowrocket 打开「配置 → Wi-Fi 上传」并保持亮屏")}
            </div>
            <div className="mt-1 text-[var(--u5-ink-3)]">
              {tr("提示：平时无需常开 Wi-Fi 上传；编辑国内直连域名时也会自动写入 iCloud Drive（Shadowrocket 文件夹）。")}
            </div>
          </div>
        ) : (
          <div className="flex flex-col gap-1.5">
            <div className="text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
              {tr("手机当前配置列表 ({0} 项，延迟 {1}ms)", wifi.files?.length ?? 0, wifi.latencyMs ?? 0)}
            </div>
            <div className="divide-y divide-[var(--u5-hairline)] rounded-[var(--u5-r-sm)] border border-[var(--u5-hairline)] bg-[var(--u5-canvas)]">
              {(wifi.files ?? []).map((f) => {
                const isTarget = f.name === "homelab-ai-split-v2.conf";
                return (
                  <div key={f.path} className="flex items-center justify-between gap-2 px-3 py-2 text-[length:var(--u5-fs-xs)]">
                    <div className="flex min-w-0 items-center gap-2">
                      <span className={`u5-mono truncate font-medium ${isTarget ? "text-[var(--u5-ink)]" : "text-[var(--u5-ink-2)]"}`}>
                        {f.name}
                      </span>
                      {isTarget && (
                        <span className="rounded bg-[color-mix(in_srgb,var(--u5-ok)_12%,transparent)] px-1.5 py-0.5 text-[11px] font-medium text-[var(--u5-ok)]">
                          {tr("当前推荐")}
                        </span>
                      )}
                    </div>
                    <span className="u5-mono shrink-0 text-[var(--u5-ink-3)]">
                      {fmtSize(f.size)}{f.date ? ` · ${f.date}` : ""}
                    </span>
                  </div>
                );
              })}
            </div>
          </div>
        )}
      </div>
    </InstrumentPanel>
  );
}

export function CnDirectDomainsPanel({
  domains,
  busyOp,
  onAddDomain,
  onRemoveDomain,
}: {
  domains: string[];
  busyOp: string | null;
  onAddDomain: (domain: string, pushWifi: boolean) => Promise<void>;
  onRemoveDomain: (domain: string, pushWifi: boolean) => Promise<void>;
}) {
  const [domainInput, setDomainInput] = useState("");
  const [pushAfterAdd, setPushAfterAdd] = useState(false);
  const [domainFilter, setDomainFilter] = useState("");
  const [domainsExpanded, setDomainsExpanded] = useState(false);

  const filteredDomains = useMemo(() => {
    const q = domainFilter.trim().toLowerCase();
    if (!q) return domains;
    return domains.filter((d) => d.includes(q));
  }, [domains, domainFilter]);

  const handleSubmit = async (e: React.FormEvent) => {
    e.preventDefault();
    const cleaned = domainInput.trim().toLowerCase().replace(/^https?:\/\//, "").replace(/\/.*$/, "").replace(/^\./, "");
    if (!cleaned) return;
    await onAddDomain(cleaned, pushAfterAdd);
    setDomainInput("");
  };

  return (
    <InstrumentPanel
      title={tr("国内 App 直连规则管理")}
      subtitle={tr("某个国内 App 开 VPN 变慢时，把它的主域名加入此处即可秒走运营商直连")}
    >
      <form onSubmit={(e) => void handleSubmit(e)} className="flex flex-col gap-2.5">
        <div className="flex flex-wrap items-center gap-2">
          <input
            type="text"
            value={domainInput}
            onChange={(e) => setDomainInput(e.target.value)}
            placeholder={tr("输入域名后缀，如 douban.com、ctrip.com")}
            aria-label={tr("新增国内直连域名")}
            className="u5-mono min-w-[220px] flex-1 rounded-[var(--u5-r-sm)] border border-[var(--u5-hairline)] bg-[var(--u5-canvas)] px-3 py-1.5 text-[length:var(--u5-fs-sm)] text-[var(--u5-ink)] outline-none focus:border-[var(--u5-blue)]"
          />
          <button
            type="submit"
            disabled={busyOp !== null || !domainInput.trim()}
            className="u5-btn u5-btn-primary"
          >
            <IconPlus size={13} />
            <span>{busyOp === "add_direct_domain" ? tr("写入中…") : tr("添加直连")}</span>
          </button>
        </div>
        <label className="inline-flex cursor-pointer items-center gap-2 text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-2)]">
          <input
            type="checkbox"
            checked={pushAfterAdd}
            onChange={(e) => setPushAfterAdd(e.target.checked)}
            className="rounded border-[var(--u5-hairline)]"
          />
          <span>{tr("写入 iCloud 配置后立即通过 Wi-Fi 推送到手机（需手机保持 Wi-Fi 上传页面开启）")}</span>
        </label>
      </form>

      <div className="mt-3 border-t border-[var(--u5-hairline)] pt-3">
        <button
          type="button"
          onClick={() => setDomainsExpanded((v) => !v)}
          className="flex w-full items-center justify-between text-left text-[length:var(--u5-fs-sm)] font-medium text-[var(--u5-ink)]"
        >
          <span>{tr("已内置高频国内直连域名 ({0})", domains.length)}</span>
          {domainsExpanded ? (
            <IconChevronDown size={14} className="text-[var(--u5-ink-3)]" />
          ) : (
            <IconChevronRight size={14} className="text-[var(--u5-ink-3)]" />
          )}
        </button>

        {domainsExpanded && (
          <div className="mt-2.5 flex flex-col gap-2.5">
            <div className="u5-search u5-search-raised">
              <IconSearch size={13} className="shrink-0 text-[var(--u5-ink-3)]" />
              <input
                value={domainFilter}
                onChange={(e) => setDomainFilter(e.target.value)}
                placeholder={tr("筛选直连域名…")}
                aria-label={tr("筛选直连域名")}
              />
            </div>
            <div className="flex max-h-56 flex-wrap gap-1.5 overflow-y-auto pr-1">
              {filteredDomains.map((d) => (
                <span
                  key={d}
                  className="u5-mono inline-flex items-center gap-1 rounded-[var(--u5-r-xs)] border border-[var(--u5-hairline)] bg-[var(--u5-canvas)] px-2 py-0.5 text-[11px] text-[var(--u5-ink-2)]"
                >
                  <span>{d}</span>
                  <button
                    type="button"
                    disabled={busyOp !== null}
                    onClick={() => void onRemoveDomain(d, pushAfterAdd)}
                    aria-label={tr("移除 {0}", d)}
                    className="text-[var(--u5-ink-3)] transition hover:text-[var(--u5-bad)]"
                  >
                    <IconX size={11} />
                  </button>
                </span>
              ))}
              {filteredDomains.length === 0 && (
                <span className="text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">{tr("无匹配域名")}</span>
              )}
            </div>
          </div>
        )}
      </div>
    </InstrumentPanel>
  );
}
