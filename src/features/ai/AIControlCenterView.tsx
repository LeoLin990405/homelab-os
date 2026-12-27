import { useCallback, useEffect, useMemo, useState } from "react";
import { tr } from "../../i18n/index.ts";
import {
  fetchV2Actions,
  runControlPlaneAction,
  type ActionAuditRecord,
  type ActionSpecItem,
  type SpokePresence,
} from "../../engine/api/controlPlaneApi";
import { StructuredResultView } from "../../components/v5/StructuredResultView";

let cachedAIState: { spokes: SpokePresence[]; catalog: ActionSpecItem[]; recent: ActionAuditRecord[] } | null = null;

const ACTION_DESC_ZH: Record<string, () => string> = {
  "compute.k3s_events": () => tr("查询 K3s 集群近期事件与告警"),
  "compute.k3s_overview": () => tr("查看 K3s 节点、命名空间、异常 Pod 与云栈入口"),
  "compute.k3s_pod_logs": () => tr("拉取指定 K3s Pod 最近 200 行运行日志"),
  "compute.k3s_pods": () => tr("按命名空间或健康状态列出 K3s Pod"),
  "compute.k3s_rollout_restart": () => tr("受白名单保护的 Deployment / StatefulSet 滚动重启"),
  "compute.longhorn_status": () => tr("查看 Longhorn 分布式存储卷健康与挂载节点"),
  "compute.velero_status": () => tr("查看 Velero 备份存储位置（BSL）与近期备份状态"),
  "compute.workloads": () => tr("列出 K3s Deployment 与 StatefulSet 副本就绪数"),
  "desktop.launch": () => tr("在控制端复制 CrossDesk ID 并唤起本地 CrossDesk 桌面客户端"),
  "desktop.screenshot": () => tr("按需抓取目标图形桌面轻量 JPEG 实时预览画面"),
  "knowledge.status": () => tr("只读查询知识库（QMD / LanceDB）、memfw 记忆数量与向量化工作流状态"),
  "knowledge.vector_run": () => tr("触发知识库/记忆库增量向量化工作流（LanceDB / Qdrant / 算力隧道重连）"),
  "machine.cache_clean": () => tr("按白名单枚举清理指定主机纯缓存目录（严禁任意路径与数据删除）"),
  "machine.memory_inspect": () => tr("深度巡检主机内存构成（Active / Wired / Compressed / Cache / Swap）、Top 内存进程与 Ollama 常驻模型"),
  "machine.ollama_unload": () => tr("卸载指定主机 Ollama 常驻内存模型（仅释放内存/显存，不删除模型文件）"),
  "machine.os_inspect": () => tr("跨平台原生系统巡检（更新包 / UCI / pmset / WSL2 / 系统信息）"),
  "machine.power": () => tr("受 L2 二次确认保护的远程主机重启"),
  "machine.process_kill": () => tr("受 L2 二次确认与关键进程白名单保护的异常进程终止（SIGTERM）"),
  "machine.service_control": () => tr("受关键服务保护的跨平台服务启停与重启"),
  "machine.service_logs": () => tr("按平台原生方式拉取指定服务最近日志（journalctl / logread / WinEvent / macOS）"),
  "machine.services": () => tr("实时抓取授权主机的运行服务、监听 TCP 端口与 Top 8 进程"),
  "machine.storage_inspect": () => tr("巡检主机挂载点容量与零风险白名单可清理缓存（不含模型与个人数据）"),
  "machine.upgrade": () => tr("受权限与风险分级保护的跨平台一键系统软件包升级"),
  "nas.apps": () => tr("列出飞牛 NAS 应用中心已装应用及可更新数量"),
  "nas.docker_action": () => tr("受控启动、停止或重启飞牛 NAS Docker 容器"),
  "nas.docker_ls": () => tr("列出飞牛 NAS 上的 Docker 容器与运行状态"),
  "nas.downloads": () => tr("查看飞牛 NAS 下载中心任务与统计"),
  "nas.files": () => tr("只读浏览飞牛 NAS 目录或按文件名检索"),
  "nas.status": () => tr("查询飞牛 NAS CPU、温度、内存、RAID 与磁盘概览"),
  "nas.storage": () => tr("查看飞牛 NAS 存储池、物理盘与单盘 SMART 健康"),
  "ops.ego_check": () => tr("检测指定节点 Ego-lite 浏览器分身就绪态"),
  "ops.ego_route": () => tr("查看跨机 Ego-lite 静态浏览器路由分工表"),
  "ops.tri_layer_status": () => tr("并发执行 Tailscale SSH + CrossDesk + Ego-lite 三层体检"),
  "router.overview": () => tr("免 LuCI 密码通过 SSH 原生读取 OpenWrt 路由接口、Wi-Fi、DHCP、服务与日志"),
  "router.service_restart": () => tr("受安全白名单校验的 OpenWrt /etc/init.d 服务重启"),
  "terminal.exec": () => tr("在已授权非隔离主机上执行受控单行免密 SSH 终端命令"),
  "thermal.diagnose": () => tr("执行只读硬件温控与风扇根因诊断"),
  "thermal.set_policy": () => tr("下发带 TTL 与 Tier 0 兜底的温控/电池策略"),
  "thermal.fan_control": () => tr("实时拉高或还原 macOS AppleSMC 硬件风扇转速（带最小转速钳位与 TTL 看门狗）"),
  "thermal.status": () => tr("读取硬件直连温度、风扇转速与电池遥测"),
};

export function AIControlCenterView() {
  const [spokes, setSpokes] = useState<SpokePresence[]>(() => cachedAIState?.spokes ?? []);
  const [catalog, setCatalog] = useState<ActionSpecItem[]>(() => cachedAIState?.catalog ?? []);
  const [recent, setRecent] = useState<ActionAuditRecord[]>(() => cachedAIState?.recent ?? []);
  const [loading, setLoading] = useState(() => !cachedAIState);
  const [tierFilter, setTierFilter] = useState<"all" | "L0" | "L1" | "L2">("all");
  const [testResult, setTestResult] = useState<{ title: string; data: unknown } | null>(null);
  const [testErr, setTestErr] = useState("");
  const [busyAction, setBusyAction] = useState<string | null>(null);

  const reload = useCallback(() => {
    fetchV2Actions()
      .then((res) => {
        const next = { spokes: res.spokes ?? [], catalog: res.catalog ?? [], recent: res.recent ?? [] };
        cachedAIState = next;
        setSpokes(next.spokes);
        setCatalog(next.catalog);
        setRecent(next.recent);
      })
      .catch((err) => {
        console.warn("Failed to load control-plane actions", err);
      })
      .finally(() => setLoading(false));
  }, []);

  useEffect(() => {
    reload();
  }, [reload]);

  const filteredCatalog = useMemo(
    () => (tierFilter === "all" ? catalog : catalog.filter((c) => c.tier === tierFilter)),
    [catalog, tierFilter],
  );

  const runQuick = async (action: string, args: Record<string, unknown> = {}) => {
    setBusyAction(action);
    setTestErr("");
    setTestResult(null);
    try {
      const rec = await runControlPlaneAction(action, args);
      setTestResult({ title: `${action} (${rec.durationMs}ms)`, data: rec.result ?? rec });
      reload();
    } catch (err) {
      setTestErr(err instanceof Error ? err.message : tr("操作失败"));
    } finally {
      setBusyAction(null);
    }
  };

  return (
    <div className="u5-pane-scroll flex-1">
      <div className="u5-studio-page">
        <header className="flex flex-wrap items-end justify-between gap-4 border-b border-[var(--u5-hairline)] pb-5">
          <div className="flex flex-col gap-1">
            <h1 className="text-[length:var(--u5-fs-lg)] font-semibold tracking-tight text-[var(--u5-ink)]">
              {tr("AI 原生控制面与双向 ActionBus")}
            </h1>
            <p className="text-[length:var(--u5-fs-sm)] text-[var(--u5-ink-3)]">
              {tr("Hub 原生 /mcp 与 Web 按钮共享同一套 L0/L1 白名单、Scope 鉴权与审计流")}
            </p>
          </div>
          <button
            type="button"
            onClick={reload}
            className="u5-btn u5-btn-secondary h-[30px] text-[length:var(--u5-fs-xs)]"
          >
            {tr("刷新状态")}
          </button>
        </header>

        {/* Dual-Spoke Execution Mesh */}
        <section className="flex flex-col gap-3">
          <div className="flex flex-wrap items-center justify-between gap-2">
            <span className="text-[length:var(--u5-fs-sm)] font-semibold text-[var(--u5-ink)]">
              {tr("已接入双向 Spoke 执行节点")} ({spokes.length})
            </span>
            <div className="flex flex-wrap items-center gap-1.5">
              <button
                type="button"
                disabled={busyAction !== null}
                onClick={() => void runQuick("knowledge.status")}
                className="u5-tactile u5-badge bg-[var(--u5-subtle)] text-[var(--u5-blue)] hover:bg-[var(--u5-hover)] disabled:opacity-50"
              >
                {tr("测试知识库快照")}
              </button>
              <button
                type="button"
                disabled={busyAction !== null}
                onClick={() => void runQuick("ops.ego_route")}
                className="u5-tactile u5-badge bg-[var(--u5-subtle)] text-[var(--u5-blue)] hover:bg-[var(--u5-hover)] disabled:opacity-50"
              >
                {tr("测试浏览器路由")}
              </button>
              <button
                type="button"
                disabled={busyAction !== null}
                onClick={() => void runQuick("compute.k3s_events", { warningsOnly: true })}
                className="u5-tactile u5-badge bg-[var(--u5-subtle)] text-[var(--u5-blue)] hover:bg-[var(--u5-hover)] disabled:opacity-50"
              >
                {tr("测试 K3s 告警")}
              </button>
            </div>
          </div>

          {spokes.length === 0 ? (
            <div className="border-y border-[var(--u5-hairline)] py-4 text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
              {loading ? tr("加载中…") : tr("暂无在线 Spoke，请在控制端启动 homelab-spoke。")}
            </div>
          ) : (
            <div
              className={`grid grid-cols-1 divide-y divide-[var(--u5-hairline)] border-y border-[var(--u5-hairline)] sm:divide-x sm:divide-y-0 ${
                spokes.length === 1 ? "sm:grid-cols-1" : spokes.length === 2 ? "sm:grid-cols-2" : "sm:grid-cols-2 lg:grid-cols-3"
              }`}
            >
              {spokes.map((sp, idx) => (
                <div key={sp.id} className={`flex flex-col gap-2 py-4 ${idx > 0 ? "sm:pl-6" : ""} ${idx < spokes.length - 1 ? "sm:pr-6" : ""}`}>
                  <div className="flex items-center justify-between gap-2">
                    <div className="flex items-center gap-2">
                      <span className={`h-2 w-2 rounded-full ${sp.online ? "bg-[var(--u5-ok)]" : "bg-[var(--u5-bad)]"}`} />
                      <span className="u5-mono text-[length:var(--u5-fs-md)] font-semibold text-[var(--u5-ink)]">{sp.id}</span>
                      {typeof sp.priority === "number" && (
                        <span className="u5-mono u5-badge bg-[var(--u5-subtle)] text-[var(--u5-ink-3)]">P{sp.priority}</span>
                      )}
                    </div>
                    <span className={`u5-mono text-[length:var(--u5-fs-xs)] ${sp.online ? "text-[var(--u5-ok)]" : "text-[var(--u5-bad)]"}`}>
                      {sp.online ? tr("在线") : tr("离线")}
                    </span>
                  </div>
                  <div className="flex flex-wrap gap-1.5">
                    {(sp.capabilities ?? []).map((c) => (
                      <span key={c} className="u5-mono u5-badge bg-[var(--u5-subtle)] text-[var(--u5-ink-2)]">
                        {c}
                      </span>
                    ))}
                  </div>
                </div>
              ))}
            </div>
          )}

          {testErr && <div className="text-[length:var(--u5-fs-xs)] text-[var(--u5-bad)]">{testErr}</div>}
          {testResult && (
            <StructuredResultView
              title={testResult.title}
              data={testResult.data}
              onClose={() => setTestResult(null)}
            />
          )}
        </section>

        {/* Open 2-Column Catalog & Audit Stream */}
        <section className="grid grid-cols-1 gap-8 lg:grid-cols-12">
          <div className="flex flex-col gap-3 lg:col-span-7">
            <div className="flex flex-wrap items-center justify-between gap-2">
              <span className="text-[length:var(--u5-fs-sm)] font-semibold text-[var(--u5-ink)]">
                {tr("原生白名单动作目录")} ({filteredCatalog.length})
              </span>
              <div className="flex items-center gap-1 text-[length:var(--u5-fs-xs)]">
                {(["all", "L0", "L1", "L2"] as const).map((tier) => (
                  <button
                    key={tier}
                    type="button"
                    onClick={() => setTierFilter(tier)}
                    className={`u5-tactile rounded-[var(--u5-r-xs)] px-2.5 py-1 ${
                      tierFilter === tier
                        ? "bg-[var(--u5-selected)] text-[var(--u5-blue)]"
                        : "text-[var(--u5-ink-3)] hover:bg-[var(--u5-hover)] hover:text-[var(--u5-ink)]"
                    }`}
                  >
                    {tier === "all" ? tr("全部") : tier === "L0" ? tr("只读 L0") : tier === "L1" ? tr("受控写 L1") : tr("高危写 L2")}
                  </button>
                ))}
              </div>
            </div>
            <div className="max-h-[420px] divide-y divide-[var(--u5-hairline)] overflow-y-auto border-t border-[var(--u5-hairline)]">
              {filteredCatalog.map((item) => (
                <div key={item.name} className="flex items-start justify-between gap-3 py-2.5">
                  <div className="min-w-0">
                    <div className="u5-mono text-[length:var(--u5-fs-xs)] font-medium text-[var(--u5-ink)]">{item.name}</div>
                    <div className="text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
                      {ACTION_DESC_ZH[item.name] ? ACTION_DESC_ZH[item.name]() : item.description}
                    </div>
                  </div>
                  <span
                    className={`u5-mono u5-badge shrink-0 ${
                      item.tier === "L2"
                        ? "bg-[var(--u5-bad-soft)] text-[var(--u5-bad)]"
                        : item.tier === "L1"
                          ? "bg-[var(--u5-warn-soft)] text-[var(--u5-warn)]"
                          : "bg-[var(--u5-ok-soft)] text-[var(--u5-ok)]"
                    }`}
                  >
                    {item.tier} · {item.capability}
                  </span>
                </div>
              ))}
            </div>
          </div>

          <div className="flex flex-col gap-3 lg:col-span-5 lg:border-l lg:border-[var(--u5-hairline)] lg:pl-7">
            <span className="text-[length:var(--u5-fs-sm)] font-semibold text-[var(--u5-ink)]">
              {tr("实时动作审计日志")} ({recent.length})
            </span>
            {recent.length === 0 ? (
              <span className="border-t border-[var(--u5-hairline)] py-4 text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
                {tr("暂无记录")}
              </span>
            ) : (
              <div className="max-h-[420px] divide-y divide-[var(--u5-hairline)] overflow-y-auto border-t border-[var(--u5-hairline)]">
                {recent.map((r) => (
                  <div key={r.id} className="flex items-start justify-between gap-2 py-2.5 text-[length:var(--u5-fs-xs)]">
                    <div className="min-w-0">
                      <div className="u5-mono truncate text-[var(--u5-ink)]">
                        {r.action}
                        {r.target ? <span className="text-[var(--u5-blue)]"> · {r.target}</span> : null}
                        <span className="ml-1 text-[var(--u5-ink-3)]">({r.tier})</span>
                      </div>
                      <div className="text-[var(--u5-ink-3)]">
                        {r.actor} → {r.spokeId || "hub"}
                      </div>
                      {r.error && (
                        <div title={r.error} className="mt-0.5 line-clamp-2 break-all u5-mono text-[var(--u5-bad)]">
                          {r.error}
                        </div>
                      )}
                    </div>
                    <div className="flex shrink-0 flex-col items-end u5-mono">
                      <span className={r.status === "ok" ? "text-[var(--u5-ok)]" : "text-[var(--u5-bad)]"}>{r.status}</span>
                      <span className="text-[var(--u5-ink-3)]">{r.durationMs}ms</span>
                    </div>
                  </div>
                ))}
              </div>
            )}
          </div>
        </section>
      </div>
    </div>
  );
}
