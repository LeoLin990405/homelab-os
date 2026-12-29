import { useCallback, useEffect, useState } from "react";
import { tr } from "../../i18n/index.ts";
import { fetchManagedAPs, type ManagedAPItem } from "../../engine/api/controlPlaneApi";

function humanAuthBadge(ap: ManagedAPItem): { label: string; cls: string } {
  if (!ap.online) {
    return { label: tr("离线"), cls: "bg-[var(--u5-bad-soft)] text-[var(--u5-bad)]" };
  }
  if (ap.driver === "miwifi") {
    if (ap.authStatus === "authenticated") {
      return { label: tr("小米官方 API · 已接管"), cls: "bg-[var(--u5-ok-soft)] text-[var(--u5-ok)]" };
    }
    if (ap.authStatus === "credentials_required") {
      return { label: tr("待配置访问凭据"), cls: "bg-[var(--u5-warn-soft)] text-[var(--u5-warn)]" };
    }
    return { label: tr("接口认证异常"), cls: "bg-[var(--u5-bad-soft)] text-[var(--u5-bad)]" };
  }
  return { label: tr("OpenWrt 主控 · 在线"), cls: "bg-[var(--u5-ok-soft)] text-[var(--u5-ok)]" };
}

function humanTxPower(raw?: string): string {
  const v = (raw || "").trim().toLowerCase();
  if (v === "max" || v === "high") return tr("穿墙满档");
  if (v === "mid" || v === "medium") return tr("标准中档");
  if (v === "min" || v === "low") return tr("节能低档");
  return raw || "—";
}

function humanEncryption(raw?: string): string {
  const v = (raw || "").trim().toLowerCase();
  if (!v) return "";
  if (v === "psk2" || v === "psk2+ccmp") return "WPA2";
  if (v === "mixed-psk") return "WPA/WPA2";
  if (v.includes("sae")) return "WPA3";
  if (v === "none") return tr("未加密");
  return raw!;
}

function humanUptime(sec?: number): string {
  if (!sec || sec <= 0) return "";
  const days = Math.floor(sec / 86400);
  const hours = Math.floor((sec % 86400) / 3600);
  const mins = Math.floor((sec % 3600) / 60);
  if (days > 0) return tr("已运行 {0} 天 {1} 小时", days, hours);
  if (hours > 0) return tr("已运行 {0} 小时 {1} 分", hours, mins);
  return tr("已运行 {0} 分钟", Math.max(1, mins));
}

export function ManagedAPsStrip({ refreshTrigger }: { refreshTrigger: number }) {
  const [aps, setAps] = useState<ManagedAPItem[]>([]);
  const [loading, setLoading] = useState(true);
  const [loadErr, setLoadErr] = useState("");

  const load = useCallback(async () => {
    try {
      const res = await fetchManagedAPs();
      if (res?.ok && Array.isArray(res.aps)) {
        setAps(res.aps);
        setLoadErr("");
      }
    } catch (err) {
      setLoadErr(err instanceof Error ? err.message : tr("AP 实况读取失败"));
    } finally {
      setLoading(false);
    }
  }, []);

  useEffect(() => {
    void load();
  }, [load, refreshTrigger]);

  if (!loading && aps.length === 0 && !loadErr) return null;

  return (
    <section className="u5-m-card p-4 lg:!rounded-none lg:!border-0 lg:!border-b lg:!border-[var(--u5-hairline)] lg:!bg-transparent lg:px-0 lg:pb-5 lg:pt-0 lg:!shadow-none">
      <div className="mb-3 flex flex-wrap items-baseline justify-between gap-2">
        <div className="flex items-baseline gap-2">
          <span className="u5-sec-title">{tr("全屋无线 AP 实时状态")}</span>
          <span className="u5-mono text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
            {tr("{0}/{1} 台在线", aps.filter((a) => a.online).length, aps.length)}
          </span>
        </div>
        <span className="text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
          {tr("信道与功率调优已交由 AI 通过官方 API 统一执行")}
        </span>
      </div>

      {loadErr && aps.length === 0 ? (
        <div className="py-3 text-[length:var(--u5-fs-xs)] text-[var(--u5-bad)]">{loadErr}</div>
      ) : loading && aps.length === 0 ? (
        <div className="grid grid-cols-1 gap-4 py-2 lg:grid-cols-3 lg:gap-6">
          {[0, 1, 2].map((i) => (
            <div key={i} className="flex flex-col gap-2">
              <span className="u5-skel-line w-36" />
              <span className="u5-skel-line h-12 w-full rounded-[var(--u5-r-sm)]" />
            </div>
          ))}
        </div>
      ) : (
        <div className="grid grid-cols-1 gap-4 lg:grid-cols-3 lg:gap-0 lg:divide-x lg:divide-[var(--u5-hairline)]">
          {aps.map((ap, idx) => {
            const badge = humanAuthBadge(ap);
            const padCls = idx === 0 ? "lg:pr-5" : idx === aps.length - 1 ? "lg:pl-5" : "lg:px-5";
            const uptime = humanUptime(ap.uptimeSec);
            return (
              <div key={ap.id} className={`flex min-w-0 flex-col gap-2.5 ${padCls}`}>
                <div className="flex items-start justify-between gap-2">
                  <div className="min-w-0">
                    <div className="flex items-center gap-2">
                      <span
                        className={`h-2 w-2 shrink-0 rounded-full ${
                          ap.online ? "bg-[var(--u5-ok)]" : "bg-[var(--u5-bad)]"
                        }`}
                      />
                      <span className="truncate text-[length:var(--u5-fs-base)] font-semibold text-[var(--u5-ink)]">
                        {ap.name || ap.id}
                      </span>
                    </div>
                    <div className="u5-mono mt-0.5 truncate text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
                      {[ap.location, ap.ip, ap.hardware && ap.romVersion ? `${ap.hardware} · ${ap.romVersion}` : ap.model]
                        .filter(Boolean)
                        .join(" · ")}
                    </div>
                  </div>
                  <span className={`u5-badge shrink-0 ${badge.cls}`}>{badge.label}</span>
                </div>

                {ap.radios && ap.radios.length > 0 ? (
                  <div className="flex flex-col gap-1.5 rounded-[var(--u5-r-sm)] border border-[var(--u5-hairline)] bg-[var(--u5-subtle)]/65 px-3 py-2 text-[length:var(--u5-fs-xs)]">
                    {ap.radios.map((r) => (
                      <div key={r.wifiIndex} className="flex items-center justify-between gap-2">
                        <span className="u5-mono flex items-center gap-1.5 font-medium text-[var(--u5-ink)]">
                          <span
                            className={`h-1.5 w-1.5 rounded-full ${
                              r.band.includes("5") ? "bg-[var(--u5-blue)]" : "bg-[var(--u5-ok)]"
                            }`}
                          />
                          {r.band} · CH {r.channel}
                          {r.bandwidth ? ` (${r.bandwidth}MHz)` : ""}
                        </span>
                        <span className="text-[var(--u5-ink-2)]">
                          {humanTxPower(r.txPower)}
                          {r.encryption ? ` · ${humanEncryption(r.encryption)}` : ""}
                        </span>
                      </div>
                    ))}
                  </div>
                ) : (
                  <div className="rounded-[var(--u5-r-sm)] bg-[var(--u5-subtle)]/70 px-3 py-2 text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-2)]">
                    {ap.driver === "openwrt-ssh"
                      ? tr("主 AP 射频数据已并入下方射频与频谱分析表")
                      : ap.error || tr("暂未获取到射频明细")}
                  </div>
                )}

                <div className="u5-mono flex flex-wrap items-center justify-between gap-x-3 gap-y-1 text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
                  <span>
                    {typeof ap.memUsagePct === "number" && ap.memUsagePct > 0
                      ? tr("内存 {0}%", Math.round(ap.memUsagePct))
                      : ""}
                    {typeof ap.cpuLoad === "number" && ap.cpuLoad > 0
                      ? tr(" · 负载 {0}", ap.cpuLoad.toFixed(2))
                      : ""}
                  </span>
                  <span>{uptime || (ap.online ? tr("状态正常") : tr("等待重连"))}</span>
                </div>
              </div>
            );
          })}
        </div>
      )}
    </section>
  );
}
