import { tr } from "../../i18n/index.ts";
import React from "react";
import type { ApRadioNode } from "../../types/network";
import type { LiveClientAuditEvent } from "../../engine/liveAdapter";
import { wifiSignalTextClass } from "../../lib/signalTone";

export interface ConnectionLogItem {
  event: LiveClientAuditEvent;
  onSelectDevice?: () => void;
}

export function formatApLabel(uplink?: string, apNodes?: ApRadioNode[]): string {
  if (!uplink) return "";
  const matched = apNodes?.find((a) => a.id === uplink || a.mac.toLowerCase() === uplink.toLowerCase());
  if (matched?.name) return matched.name;
  if (uplink === "router" || uplink === "br-lan" || uplink.startsWith("gw-")) return tr("主路由");
  if (/^ap[-_]/i.test(uplink)) return tr("未知 AP");
  return uplink;
}

export function formatBandText(band?: string, ssid?: string): string {
  const b = (band || "").toLowerCase();
  if (b === "5g") return "5 GHz";
  if (b === "2.4g") return "2.4 GHz";
  if (b === "iot") return "2.4 GHz IoT";
  if (b === "wired") return tr("有线直连");
  if (ssid && /有线直连|^Wired/.test(ssid)) return tr("有线直连");
  return "";
}

function formatDurationSec(sec?: number): string {
  if (!sec || !Number.isFinite(sec) || sec < 60) return "";
  const m = Math.floor(sec / 60);
  if (m < 60) return `${m}m`;
  const h = Math.floor(m / 60);
  const rm = m % 60;
  if (h < 24) return rm > 0 ? `${h}h ${rm}m` : `${h}h`;
  const d = Math.floor(h / 24);
  const rh = h % 24;
  return rh > 0 ? `${d}d ${rh}h` : `${d}d`;
}

export function extractDurationLabel(ev: LiveClientAuditEvent): string {
  if (ev.durationSec && ev.durationSec >= 60) {
    return formatDurationSec(ev.durationSec);
  }
  const match = ev.detail?.match(/(?:本次在线|online for)\s*([^）)]+)/);
  return match ? match[1].trim() : "";
}

function formatEventTimeOnly(ev: LiveClientAuditEvent): string {
  const d = ev.ts ? new Date(ev.ts * 1000) : null;
  if (d && Number.isFinite(d.getTime())) {
    const hh = String(d.getHours()).padStart(2, "0");
    const mm = String(d.getMinutes()).padStart(2, "0");
    return `${hh}:${mm}`;
  }
  return ev.time?.slice(11, 16) || "-";
}

function formatEventDateTime(ev: LiveClientAuditEvent): string {
  const d = ev.ts ? new Date(ev.ts * 1000) : null;
  if (d && Number.isFinite(d.getTime())) {
    const m = d.getMonth() + 1;
    const day = d.getDate();
    const hh = String(d.getHours()).padStart(2, "0");
    const mm = String(d.getMinutes()).padStart(2, "0");
    return tr("{0}月{1}日 {2}:{3}", m, day, hh, mm);
  }
  return ev.time?.slice(5, 16) || "-";
}

export function cleanSsid(ssid?: string): string {
  if (!ssid) return "";
  if (/有线直连|^Wired/.test(ssid)) return "";
  return ssid.replace(/\s*\((?:5G|2\.4G)\)\s*$/i, "").trim();
}

function dotClass(kind: LiveClientAuditEvent["kind"]): string {
  switch (kind) {
    case "online":
      return "bg-[var(--u5-ok)]";
    case "roam":
      return "bg-[var(--u5-blue)]";
    case "ip_change":
      return "bg-[var(--u5-warn)]";
    default:
      return "border-[1.75px] border-[var(--u5-offline)] bg-[var(--u5-surface)]";
  }
}

export function renderHeadline(ev: LiveClientAuditEvent, apNodes?: ApRadioNode[]): React.ReactNode {
  const ssid = cleanSsid(ev.ssid);
  const ap = formatApLabel(ev.uplink, apNodes);
  const accent = "font-medium text-[var(--u5-ink)]";

  if (ev.kind === "online") {
    if (ssid && ap) {
      return (
        <>
          {tr("已连接")}{" "}<span className={accent}>{ssid}</span>{" "}{tr("于")}{" "}<span className={accent}>{ap}</span>
        </>
      );
    }
    if (ssid) {
      return (
        <>
          {tr("已连接")}{" "}<span className={accent}>{ssid}</span>
        </>
      );
    }
    if (ev.band === "wired" || /有线|by wire/.test(ev.detail ?? "")) {
      return (
        <>
          {tr("有线接入")}{" "}<span className={accent}>{ap || tr("局域网")}</span>
        </>
      );
    }
    return ev.detail || tr("设备上线");
  }

  if (ev.kind === "offline") {
    if (ssid) {
      return (
        <>
          {tr("已断开")}{" "}<span className={accent}>{ssid}</span>
        </>
      );
    }
    if (ap) {
      return (
        <>
          {tr("已断开")}{" "}<span className={accent}>{ap}</span>
        </>
      );
    }
    return tr("设备离线");
  }

  if (ev.kind === "roam") {
    const target = ssid || ap;
    if (target) {
      return (
        <>
          {tr("漫游至")}{" "}<span className={accent}>{target}</span>
          {ssid && ap ? (
            <>
              {" "}{tr("于")}{" "}<span className={accent}>{ap}</span>
            </>
          ) : null}
        </>
      );
    }
    return ev.detail || tr("节点漫游");
  }

  if (ev.ip) {
    return (
      <>
        {tr("IP 变更至")}{" "}<span className={`u5-mono ${accent}`}>{ev.ip}</span>
      </>
    );
  }
  return ev.detail || tr("IP 变更");
}

/**
 * Connection log of one device: a vertical timeline rail with unified Wi-Fi signal colors.
 */
export function ConnectionLogList({
  items,
  hideDate = false,
  apNodes,
}: {
  items: ConnectionLogItem[];
  hideDate?: boolean;
  apNodes?: ApRadioNode[];
}) {
  return (
    <ol className="flex flex-col">
      {items.map(({ event: ev, onSelectDevice }, idx) => {
        const isLast = idx === items.length - 1;
        const bandText = formatBandText(ev.band, ev.ssid);
        const duration = ev.kind === "offline" ? extractDurationLabel(ev) : "";
        const hasRssi = typeof ev.rssiDbm === "number" && ev.rssiDbm < 0;
        const rssiText = hasRssi
          ? ev.kind === "offline"
            ? tr("末次 {0} dBm", ev.rssiDbm)
            : `${ev.rssiDbm} dBm`
          : "";

        let subLeft = bandText;
        if (ev.kind === "ip_change" && ev.detail) {
          subLeft = ev.detail.replace(/^(?:IP 变更|IP changed)[：:]\s*/, "");
        } else if (ev.kind === "roam" && ev.detail) {
          const roamPath = ev.detail.replace(/^(?:切换网络|Network changed)[：:]\s*/, "");
          subLeft = bandText ? `${bandText} / ${roamPath}` : roamPath;
        } else if (!subLeft && ev.ssid && !ev.detail?.includes(ev.ssid)) {
          subLeft = ev.ssid;
        }

        const rightMid = rssiText || (ev.kind === "offline" ? duration : ev.ip || "");
        const rightBot = rssiText
          ? duration || ev.ip || ""
          : ev.kind === "offline"
            ? ev.ip || ""
            : "";

        const content = (
          <div className="min-w-0 flex-1 pb-3.5">
            <div className="flex items-baseline justify-between gap-2 text-[length:var(--u5-fs-base)] leading-[1.4] text-[var(--u5-ink-2)]">
              <div className="min-w-0 [overflow-wrap:anywhere]">{renderHeadline(ev, apNodes)}</div>
              {rightMid && (
                <span
                  className={`u5-mono shrink-0 whitespace-nowrap text-[length:var(--u5-fs-sm)] ${
                    hasRssi ? `font-medium ${wifiSignalTextClass(ev.rssiDbm)}` : "text-[var(--u5-ink-3)]"
                  }`}
                >
                  {rightMid}
                </span>
              )}
            </div>

            <div className="mt-1 flex items-center justify-between gap-2 text-[length:var(--u5-fs-sm)] leading-[1.35] text-[var(--u5-ink-3)]">
              <span className="inline-flex min-w-0 items-center gap-2">
                <time className="u5-mono whitespace-nowrap" title={ev.time}>
                  {hideDate ? formatEventTimeOnly(ev) : formatEventDateTime(ev)}
                </time>
                {subLeft && (
                  <span className="truncate border-l border-[var(--u5-hairline)] pl-2">{subLeft}</span>
                )}
              </span>
              {(rightBot || (rssiText && duration && ev.ip)) && (
                <span className="u5-mono shrink-0 whitespace-nowrap text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
                  {rightBot || ev.ip}
                </span>
              )}
            </div>
          </div>
        );

        return (
          <li
            key={`${ev.ts}-${ev.mac}-${ev.kind}-${idx}`}
            className="relative flex items-stretch gap-3"
          >
            <div className="relative flex w-3.5 shrink-0 flex-col items-center">
              <span className={`z-10 mt-[5.5px] h-[7px] w-[7px] shrink-0 rounded-full ${dotClass(ev.kind)}`} />
              {!isLast && <span className="mt-1.5 w-px flex-1 bg-[var(--u5-hairline)]" aria-hidden="true" />}
            </div>
            {onSelectDevice ? (
              <button
                type="button"
                onClick={onSelectDevice}
                className="-mx-1.5 min-w-0 flex-1 rounded-[var(--u5-r-sm)] px-1.5 text-left transition-colors hover:bg-[var(--u5-hover)]/60"
              >
                {content}
              </button>
            ) : (
              content
            )}
          </li>
        );
      })}
    </ol>
  );
}
