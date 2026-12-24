import { tr } from "../../i18n/index.ts";
import type { FleetNode, SpokeNASSnapshot, SpokeSnapshot } from "../../types/network";

function fmtSize(gb: number): string {
  return gb >= 1024 ? `${(gb / 1024).toFixed(2)} TB` : `${gb >= 100 ? Math.round(gb) : gb.toFixed(1)} GB`;
}

function formatAge(ageSec?: number): string {
  if (typeof ageSec !== "number" || ageSec < 0) return "";
  if (ageSec < 60) return tr("{0} 秒前", Math.round(ageSec));
  if (ageSec < 3600) return tr("{0} 分钟前", Math.round(ageSec / 60));
  return tr("{0} 小时前", Math.round(ageSec / 3600));
}

export function DualNasPanel({
  spoke,
  fleetNodes,
}: {
  spoke?: SpokeSnapshot;
  fleetNodes?: FleetNode[];
}) {
  const spokeNas = spoke?.nas ?? [];
  const fleetNas = (fleetNodes ?? []).filter(
    (n) => (n.tags ?? []).includes("nas") || (n.group ?? "").includes("NAS"),
  );
  if (spokeNas.length === 0 && fleetNas.length === 0) return null;

  const fleetById = new Map(fleetNas.map((n) => [n.id.toLowerCase(), n]));

  return (
    <section className="flex flex-col gap-3.5">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <div className="flex items-center gap-2.5">
          <span className="text-[length:var(--u5-fs-md)] font-semibold text-[var(--u5-ink)]">
            {tr("双 NAS 存储中心")}
          </span>
          {spoke && (
            <span
              className={`u5-mono text-[length:var(--u5-fs-xs)] ${
                spoke.stale ? "text-[var(--u5-warn)]" : "text-[var(--u5-ok)]"
              }`}
            >
              {spoke.stale
                ? tr("fnos-cli 缓存陈旧 · {0}", formatAge(spoke.ageSec))
                : tr("fnos-cli 实时 · {0}", formatAge(spoke.ageSec))}
            </span>
          )}
        </div>
        <span className="u5-mono text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
          {tr("Prometheus 多卷 24×7 兜底")}
        </span>
      </div>

      <div className="grid grid-cols-1 gap-4 lg:grid-cols-2">
        {(spokeNas.length > 0
          ? spokeNas
          : fleetNas.map(
              (f): SpokeNASSnapshot => ({
                profile: f.id,
                name: f.name,
                online: f.online,
                load1: f.load1,
                tempC: f.tempC,
                memUsedGb: f.memUsedGb,
                memTotalGb: f.memTotalGb,
                dockerAvailable: false,
              }),
            )
        ).map((nas) => {
          const prom = fleetById.get(nas.profile.toLowerCase());
          const volumes = prom?.volumes ?? [];
          const arrays = "arrays" in nas ? nas.arrays ?? [] : [];
          const disks = "disks" in nas ? nas.disks ?? [] : [];
          const webHref = prom?.webUrl && /^https?:\/\//i.test(prom.webUrl) ? prom.webUrl : undefined;

          return (
            <div key={nas.profile} className="u5-m-card flex flex-col gap-3.5 p-4">
              <div className="flex flex-wrap items-center justify-between gap-2">
                <div className="flex min-w-0 items-center gap-2">
                  <span className={`h-2.5 w-2.5 shrink-0 rounded-full ${nas.online ? "bg-[var(--u5-ok)]" : "bg-[var(--u5-bad)]"}`} />
                  <span className="truncate text-[length:var(--u5-fs-md)] font-semibold text-[var(--u5-ink)]">
                    {prom?.name || nas.name || nas.profile.toUpperCase()}
                  </span>
                </div>
                <div className="flex items-center gap-2.5">
                  {typeof nas.tempC === "number" && (
                    <span className="u5-mono text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-2)]">
                      {Math.round(nas.tempC)}°C
                    </span>
                  )}
                  {webHref && (
                    <a
                      href={webHref}
                      target="_blank"
                      rel="noreferrer"
                      className="text-[length:var(--u5-fs-xs)] text-[var(--u5-blue)] hover:underline"
                    >
                      fnOS
                    </a>
                  )}
                </div>
              </div>

              {"cpuModel" in nas && nas.cpuModel && (
                <span className="truncate text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
                  {nas.cpuModel}
                </span>
              )}

              <div className="flex flex-wrap gap-x-4 gap-y-1 u5-mono text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-2)]">
                {typeof nas.load1 === "number" && <span>{tr("负载")} {nas.load1.toFixed(2)}</span>}
                {typeof nas.memUsedGb === "number" && typeof nas.memTotalGb === "number" && (
                  <span>{tr("内存")} {nas.memUsedGb.toFixed(1)}/{nas.memTotalGb.toFixed(1)}G</span>
                )}
                {"dockerAvailable" in nas && nas.dockerAvailable && (
                  <span className="text-[var(--u5-ok)]">
                    Docker {nas.dockerRunning ?? 0}/{nas.dockerTotal ?? 0}
                  </span>
                )}
                {"appsTotal" in nas && typeof nas.appsTotal === "number" && (
                  <span>
                    {tr("应用")} {nas.appsTotal}
                    {(nas.appsUpgradeable ?? 0) > 0 ? ` (${tr("可更新")} ${nas.appsUpgradeable})` : ""}
                  </span>
                )}
              </div>

              {arrays.length > 0 && (
                <div className="flex flex-col gap-2">
                  <span className="text-[length:var(--u5-fs-xs)] font-medium text-[var(--u5-ink-3)]">
                    {tr("fnOS 存储池 / RAID")}
                  </span>
                  {arrays.map((arr) => {
                    const mdState = (arr.md ?? []).map((m) => `${m.name}:${m.state}`).join(", ");
                    const barColor =
                      arr.usedPct >= 92
                        ? "bg-[var(--u5-bad)]"
                        : arr.usedPct >= 85
                          ? "bg-[var(--u5-warn)]"
                          : "bg-[var(--u5-blue)]";
                    return (
                      <div key={arr.name} className="flex flex-col gap-1">
                        <div className="flex items-center justify-between gap-2 text-[length:var(--u5-fs-xs)]">
                          <span className="truncate text-[var(--u5-ink)]">
                            {arr.comment || arr.mountpoint || arr.name}
                            {arr.level ? ` (${arr.level.toUpperCase()})` : ""}
                            {mdState ? ` · ${mdState}` : ""}
                          </span>
                          <span className="u5-mono shrink-0 text-[var(--u5-ink-2)]">
                            {fmtSize(arr.usedGb)} / {fmtSize(arr.totalGb)} ({arr.usedPct.toFixed(1)}%)
                          </span>
                        </div>
                        <div className="h-1.5 w-full overflow-hidden rounded-full bg-[var(--u5-hairline)]">
                          <div className={`h-full ${barColor}`} style={{ width: `${Math.min(100, Math.max(2, arr.usedPct))}%` }} />
                        </div>
                      </div>
                    );
                  })}
                </div>
              )}

              {volumes.length > 0 && (
                <div className="flex flex-col gap-1.5">
                  <span className="text-[length:var(--u5-fs-xs)] font-medium text-[var(--u5-ink-3)]">
                    {tr("实时挂载卷")}
                  </span>
                  {volumes.map((v) => {
                    const barColor =
                      v.usedPct >= 92
                        ? "bg-[var(--u5-bad)]"
                        : v.usedPct >= 85
                          ? "bg-[var(--u5-warn)]"
                          : "bg-[var(--u5-ok)]";
                    return (
                      <div key={v.mount} className="flex flex-col gap-1">
                        <div className="flex items-center justify-between gap-2 u5-mono text-[length:var(--u5-fs-xs)]">
                          <span className="truncate text-[var(--u5-ink-2)]">{v.mount}</span>
                          <span className="shrink-0 text-[var(--u5-ink-2)]">
                            {fmtSize(v.usedGb)} / {fmtSize(v.totalGb)} ({v.usedPct.toFixed(1)}%)
                          </span>
                        </div>
                        <div className="h-1.5 w-full overflow-hidden rounded-full bg-[var(--u5-hairline)]">
                          <div className={`h-full ${barColor}`} style={{ width: `${Math.min(100, Math.max(2, v.usedPct))}%` }} />
                        </div>
                      </div>
                    );
                  })}
                </div>
              )}

              {disks.length > 0 && (
                <div className="flex flex-col gap-1">
                  <span className="text-[length:var(--u5-fs-xs)] font-medium text-[var(--u5-ink-3)]">
                    {tr("物理磁盘")} ({disks.length})
                  </span>
                  <div className="grid grid-cols-1 gap-1 sm:grid-cols-2">
                    {disks.slice(0, 8).map((d) => (
                      <div
                        key={d.name}
                        className="flex items-center justify-between gap-2 rounded-[6px] border border-[var(--u5-hairline)] px-2.5 py-1.5 text-[length:var(--u5-fs-xs)]"
                      >
                        <span className="truncate u5-mono text-[var(--u5-ink)]">
                          {d.name}{d.model ? ` · ${d.model}` : ""}
                        </span>
                        <span className="u5-mono shrink-0 text-[var(--u5-ink-3)]">
                          {typeof d.sizeGb === "number" ? fmtSize(d.sizeGb) : d.group || ""}
                        </span>
                      </div>
                    ))}
                  </div>
                </div>
              )}
            </div>
          );
        })}
      </div>
    </section>
  );
}
