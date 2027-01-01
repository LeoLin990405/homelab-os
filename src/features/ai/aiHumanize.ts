import { tr } from "../../i18n/index.ts";
import type { ActionAuditRecord, ActionSpecItem, SpokePresence } from "../../engine/api/controlPlaneApi";

export type AiActionCategory = "all" | "machine" | "nas" | "k3s" | "thermal" | "knowledge";

export interface HumanActionMeta {
  title: () => string;
  summary: () => string;
  category: Exclude<AiActionCategory, "all">;
  /** True when the action is read-only L0 and safe to run with zero arguments for channel verification. */
  quickVerify?: boolean;
  cliExample?: string;
}

export const AI_ACTION_CATEGORIES: Array<{ id: AiActionCategory; label: () => string }> = [
  { id: "all", label: () => tr("全部领域") },
  { id: "machine", label: () => tr("主机与系统") },
  { id: "nas", label: () => tr("飞牛 NAS") },
  { id: "k3s", label: () => tr("K3s 算力") },
  { id: "thermal", label: () => tr("温控与桌面") },
  { id: "knowledge", label: () => tr("知识与浏览") },
];

export const AI_ACTION_META: Record<string, HumanActionMeta> = {
  // K3s & Compute
  "compute.k3s_overview": {
    title: () => tr("查看 K3s 集群总览"),
    summary: () => tr("查看集群节点在线状态、命名空间分布与异常 Pod"),
    category: "k3s",
    quickVerify: true,
    cliExample: "hl action run compute.k3s_overview",
  },
  "compute.k3s_events": {
    title: () => tr("查看 K3s 集群告警事件"),
    summary: () => tr("排查集群近期调度失败、重启或健康探针告警"),
    category: "k3s",
    quickVerify: true,
    cliExample: "hl action run compute.k3s_events '{\"warningsOnly\":true}'",
  },
  "compute.k3s_pods": {
    title: () => tr("列出 K3s 容器实例"),
    summary: () => tr("按命名空间或异常状态检索集群内运行的 Pod"),
    category: "k3s",
    quickVerify: true,
    cliExample: "hl action run compute.k3s_pods",
  },
  "compute.k3s_pod_logs": {
    title: () => tr("读取 K3s 容器运行日志"),
    summary: () => tr("拉取指定容器最近 200 行输出用于排障"),
    category: "k3s",
    cliExample: "hl action run compute.k3s_pod_logs '{\"namespace\":\"default\",\"pod\":\"<pod>\"}'",
  },
  "compute.k3s_rollout_restart": {
    title: () => tr("滚动重启 K3s 工作负载"),
    summary: () => tr("在非系统命名空间安全触发无中断滚动重启"),
    category: "k3s",
    cliExample: "hl action run compute.k3s_rollout_restart '{\"namespace\":\"default\",\"deployment\":\"<name>\"}'",
  },
  "compute.longhorn_status": {
    title: () => tr("检查分布式存储卷健康"),
    summary: () => tr("查看 Longhorn 卷副本状态与挂载节点"),
    category: "k3s",
    quickVerify: true,
    cliExample: "hl action run compute.longhorn_status",
  },
  "compute.velero_status": {
    title: () => tr("查看集群备份状态"),
    summary: () => tr("核对 Velero 备份仓库连通性与近期备份记录"),
    category: "k3s",
    quickVerify: true,
    cliExample: "hl action run compute.velero_status",
  },
  "compute.workloads": {
    title: () => tr("查看 K3s 副本就绪数"),
    summary: () => tr("核对 Deployment 与 StatefulSet 期望与实际副本数"),
    category: "k3s",
    quickVerify: true,
    cliExample: "hl action run compute.workloads",
  },

  // Knowledge & Browser Ops
  "knowledge.status": {
    title: () => tr("检查知识库与向量状态"),
    summary: () => tr("查看全闪 LanceDB、QMD 文档数、记忆条数与向量流水线"),
    category: "knowledge",
    quickVerify: true,
    cliExample: "hl action run knowledge.status",
  },
  "knowledge.vector_run": {
    title: () => tr("触发知识库增量向量化"),
    summary: () => tr("手动唤醒 LanceDB / 记忆库向量同步或重连算力隧道"),
    category: "knowledge",
    cliExample: "hl action run knowledge.vector_run '{\"pipeline\":\"lancedb\"}'",
  },
  "ops.tri_layer_status": {
    title: () => tr("执行全网三层连通体检"),
    summary: () => tr("并发检查全网主机 SSH、CrossDesk 桌面与浏览器就绪态"),
    category: "knowledge",
    quickVerify: true,
    cliExample: "hl action run ops.tri_layer_status",
  },
  "ops.ego_route": {
    title: () => tr("查看浏览器跨机路由分工"),
    summary: () => tr("读取各主机固定绑定的 Ego-lite 浏览器分工规则"),
    category: "knowledge",
    quickVerify: true,
    cliExample: "hl action run ops.ego_route",
  },
  "ops.ego_check": {
    title: () => tr("检测指定节点浏览器就绪态"),
    summary: () => tr("验证授权主机上的 Ego-lite 浏览器进程与控制端口"),
    category: "knowledge",
    cliExample: "hl action run ops.ego_check '{\"node\":\"m4a\"}'",
  },

  // memfw Memory Workspace
  "memfw.overview": {
    title: () => tr("查看 memfw 记忆库全景"),
    summary: () => tr("统计权威记忆条数、层级分布、待审候选队列与会话库规模"),
    category: "knowledge",
    quickVerify: true,
    cliExample: "hl action run memfw.overview",
  },
  "memfw.candidates_list": {
    title: () => tr("列出待审阅记忆候选队列"),
    summary: () => tr("按类型查看待审候选、夜间摘要、已采纳与已驳回归档列表"),
    category: "knowledge",
    quickVerify: true,
    cliExample: "hl action run memfw.candidates_list '{\"category\":\"remember\"}'",
  },
  "memfw.candidate_preview": {
    title: () => tr("预检单条记忆候选全文"),
    summary: () => tr("只读运行 dry-run 冲突校验并查看候选记忆的完整 Markdown 内容"),
    category: "knowledge",
    cliExample: "hl action run memfw.candidate_preview '{\"relativePath\":\"_candidates/remember/<file>.md\"}'",
  },
  "memfw.candidate_apply": {
    title: () => tr("人工确认采纳候选入库"),
    summary: () => tr("将已核对的待审候选正式写入 memfw 权威记忆库"),
    category: "knowledge",
    cliExample: "hl action run memfw.candidate_apply '{\"relativePath\":\"_candidates/remember/<file>.md\"}'",
  },
  "memfw.candidate_reject": {
    title: () => tr("无损驳回归档候选记录"),
    summary: () => tr("将候选或空白夜间摘要移入 rejected 归档目录，不删除原始文件"),
    category: "knowledge",
    cliExample: "hl action run memfw.candidate_reject '{\"relativePath\":\"_candidates/remember/<file>.md\"}'",
  },
  "memfw.search": {
    title: () => tr("检索或浏览权威记忆库"),
    summary: () => tr("按关键词与层级检索 memfw 权威库中的所有已确认记忆"),
    category: "knowledge",
    quickVerify: true,
    cliExample: "hl action run memfw.search '{\"query\":\"homelab\",\"limit\":20}'",
  },
  "memfw.show": {
    title: () => tr("阅读单条权威记忆全文"),
    summary: () => tr("按记忆编号拉取完整的 Markdown 正文、标签与元数据"),
    category: "knowledge",
    cliExample: "hl action run memfw.show '{\"memoryId\":\"<id>\"}'",
  },
  "memfw.add": {
    title: () => tr("手动新增权威记忆条目"),
    summary: () => tr("由人工直接向指定层级写入新的长期记忆文档"),
    category: "knowledge",
    cliExample: "hl action run memfw.add '{\"title\":\"<title>\",\"body\":\"<body>\",\"layer\":\"current\"}'",
  },
  "memfw.layer_set": {
    title: () => tr("调整记忆层级归属"),
    summary: () => tr("在近期、沉淀与锚点层级之间移动指定的权威记忆条目"),
    category: "knowledge",
    cliExample: "hl action run memfw.layer_set '{\"memoryId\":\"<id>\",\"layer\":\"consolidated\"}'",
  },
  "memfw.dream_run": {
    title: () => tr("触发记忆离线整理或过期标记"),
    summary: () => tr("运行 memfw Dream 离线归纳生成新候选，或标记 30 天过期候选"),
    category: "knowledge",
    cliExample: "hl action run memfw.dream_run '{\"mode\":\"dream\"}'",
  },

  // Thermal & Remote Desktop
  "thermal.status": {
    title: () => tr("读取硬件温度与风扇转速"),
    summary: () => tr("直连采集全网节点温度、风扇转速与电池健康数据"),
    category: "thermal",
    quickVerify: true,
    cliExample: "hl action run thermal.status '{\"host\":\"all\"}'",
  },
  "thermal.diagnose": {
    title: () => tr("诊断硬件发热根因"),
    summary: () => tr("只读分析高负载发热进程与散热瓶颈"),
    category: "thermal",
    cliExample: "hl action run thermal.diagnose '{\"host\":\"m5\"}'",
  },
  "thermal.set_policy": {
    title: () => tr("下发温控与电池保护策略"),
    summary: () => tr("临时调整带自动过期的温控或充电上限策略"),
    category: "thermal",
    cliExample: "hl action run thermal.set_policy '{\"host\":\"m5\",\"ttl\":60}'",
  },
  "thermal.fan_control": {
    title: () => tr("调节 Mac 硬件风扇转速"),
    summary: () => tr("切换自动/强风/满速散热，带最低转速与超时自动还原"),
    category: "thermal",
    cliExample: "hl action run thermal.fan_control '{\"host\":\"m5\",\"mode\":\"status\"}'",
  },
  "desktop.launch": {
    title: () => tr("唤起远程桌面客户端"),
    summary: () => tr("复制目标机器远程码并在本地拉起 CrossDesk 窗口"),
    category: "thermal",
    cliExample: "hl action run desktop.launch '{\"host\":\"m4a\"}'",
  },
  "desktop.screenshot": {
    title: () => tr("抓取远程桌面实时预览"),
    summary: () => tr("按需截取压缩后的图形桌面画面用于状态核验"),
    category: "thermal",
    cliExample: "hl action run desktop.screenshot '{\"host\":\"m4a\"}'",
  },

  // fnOS NAS
  "nas.status": {
    title: () => tr("查看飞牛 NAS 运行概览"),
    summary: () => tr("读取 NAS 处理器、温度、内存占用、RAID 与磁盘列表"),
    category: "nas",
    cliExample: "hl action run nas.status '{\"profile\":\"flash\"}'",
  },
  "nas.storage": {
    title: () => tr("检查 NAS 存储池与盘体健康"),
    summary: () => tr("查看存储池容量、物理硬盘温度与 SMART 体检指标"),
    category: "nas",
    cliExample: "hl action run nas.storage '{\"profile\":\"ha500\"}'",
  },
  "nas.spindown": {
    title: () => tr("查看或控制机械盘休眠停转"),
    summary: () => tr("零唤醒巡检机械硬盘停转态，支持低功耗或恢复全力模式"),
    category: "nas",
    cliExample: "hl action run nas.spindown '{\"host\":\"gen8\",\"action\":\"status\"}'",
  },
  "nas.docker_ls": {
    title: () => tr("列出 NAS 容器运行状态"),
    summary: () => tr("查看飞牛 NAS 上已部署的 Docker 容器清单"),
    category: "nas",
    cliExample: "hl action run nas.docker_ls '{\"profile\":\"ha500\"}'",
  },
  "nas.docker_action": {
    title: () => tr("启停或重启 NAS 容器"),
    summary: () => tr("受白名单约束启动、停止或重启指定 Docker 容器"),
    category: "nas",
    cliExample: "hl action run nas.docker_action '{\"profile\":\"ha500\",\"container\":\"<name>\",\"action\":\"restart\"}'",
  },
  "nas.apps": {
    title: () => tr("查看飞牛应用中心套件"),
    summary: () => tr("列出已安装系统套件及待更新应用数量"),
    category: "nas",
    cliExample: "hl action run nas.apps '{\"profile\":\"ha500\"}'",
  },
  "nas.files": {
    title: () => tr("只读浏览或检索 NAS 文件"),
    summary: () => tr("按目录或文件名查询 NAS 文件列表，不可修改或删除"),
    category: "nas",
    cliExample: "hl action run nas.files '{\"profile\":\"ha500\",\"path\":\"/\"}'",
  },
  "nas.downloads": {
    title: () => tr("查看 NAS 下载中心进度"),
    summary: () => tr("查询下载任务队列状态与速率统计"),
    category: "nas",
    cliExample: "hl action run nas.downloads '{\"profile\":\"ha500\"}'",
  },

  // Machines & Routers
  "machine.os_inspect": {
    title: () => tr("巡检主机系统与可更新包"),
    summary: () => tr("读取系统可升级软件包、路由配置、电源或 WSL2 信息"),
    category: "machine",
    cliExample: "hl action run machine.os_inspect '{\"host\":\"m5\",\"kind\":\"updates\"}'",
  },
  "machine.memory_inspect": {
    title: () => tr("检查主机内存与常驻模型"),
    summary: () => tr("查看内存明细、交换区、内存大户进程与 Ollama 加载模型"),
    category: "machine",
    cliExample: "hl action run machine.memory_inspect '{\"host\":\"m5\"}'",
  },
  "machine.storage_inspect": {
    title: () => tr("检查主机磁盘与可清缓存"),
    summary: () => tr("巡检挂载点剩余空间与零风险白名单缓存体积"),
    category: "machine",
    cliExample: "hl action run machine.storage_inspect '{\"host\":\"m5\"}'",
  },
  "machine.services": {
    title: () => tr("查看主机运行服务与端口"),
    summary: () => tr("采集系统守护进程、监听 TCP 端口及高占用进程"),
    category: "machine",
    cliExample: "hl action run machine.services '{\"host\":\"m5\"}'",
  },
  "machine.service_logs": {
    title: () => tr("拉取主机服务运行日志"),
    summary: () => tr("按平台原生方式读取指定服务近期日志用于定位报错"),
    category: "machine",
    cliExample: "hl action run machine.service_logs '{\"host\":\"ha500\",\"service\":\"<svc>\",\"lines\":80}'",
  },
  "machine.service_control": {
    title: () => tr("启停或重启主机系统服务"),
    summary: () => tr("受关键服务保护，仅允许操作非核心业务守护进程"),
    category: "machine",
    cliExample: "hl action run machine.service_control '{\"host\":\"ha500\",\"service\":\"<svc>\",\"action\":\"restart\"}'",
  },
  "machine.cache_clean": {
    title: () => tr("清理主机白名单安全缓存"),
    summary: () => tr("仅释放可再生临时缓存，严禁触碰模型与个人数据"),
    category: "machine",
    cliExample: "hl action run machine.cache_clean '{\"host\":\"m5\",\"target\":\"<target>\"}'",
  },
  "machine.ollama_unload": {
    title: () => tr("释放 Ollama 常驻内存模型"),
    summary: () => tr("将模型从内存/显存卸载以腾出算力，不删除权重文件"),
    category: "machine",
    cliExample: "hl action run machine.ollama_unload '{\"host\":\"m4a\",\"model\":\"<model>\"}'",
  },
  "machine.upgrade": {
    title: () => tr("一键升级主机系统软件包"),
    summary: () => tr("按平台安全执行软件包升级，高风险设备需额外确认"),
    category: "machine",
    cliExample: "hl action run machine.upgrade '{\"host\":\"vps-kimi\"}'",
  },
  "machine.power": {
    title: () => tr("远程重启、休眠或切换功耗"),
    summary: () => tr("受高危二次确认保护的电源与休眠控制指令"),
    category: "machine",
    cliExample: "hl action run machine.power '{\"host\":\"<host>\",\"action\":\"sleep\",\"confirm\":true}'",
  },
  "machine.process_kill": {
    title: () => tr("终止指定异常进程"),
    summary: () => tr("受高危确认与核心进程保护，向失控进程发送退出信号"),
    category: "machine",
    cliExample: "hl action run machine.process_kill '{\"host\":\"<host>\",\"pid\":1234,\"confirm\":true}'",
  },
  "router.overview": {
    title: () => tr("查看软路由运行与无线状态"),
    summary: () => tr("免密读取路由接口、Wi-Fi、DHCP 租约、服务与日志"),
    category: "machine",
    cliExample: "hl action run router.overview '{\"host\":\"n100\"}'",
  },
  "router.service_restart": {
    title: () => tr("重启软路由指定网络服务"),
    summary: () => tr("在白名单范围内安全重启 OpenWrt 系统服务"),
    category: "machine",
    cliExample: "hl action run router.service_restart '{\"host\":\"n100\",\"service\":\"dnsmasq\"}'",
  },
  "terminal.exec": {
    title: () => tr("执行单行受控远程命令"),
    summary: () => tr("在授权主机运行限时单行终端命令并回传结果"),
    category: "machine",
    cliExample: "hl action run terminal.exec '{\"host\":\"flash\",\"cmd\":\"uptime\"}'",
  },
};

export function getActionHumanTitle(specOrName: ActionSpecItem | string): string {
  const name = typeof specOrName === "string" ? specOrName : specOrName.name;
  const meta = AI_ACTION_META[name];
  if (meta) return meta.title();
  return name;
}

export function getActionHumanSummary(spec: ActionSpecItem): string {
  const meta = AI_ACTION_META[spec.name];
  if (meta) return meta.summary();
  return spec.description;
}

export function getActionCategory(spec: ActionSpecItem): Exclude<AiActionCategory, "all"> {
  const meta = AI_ACTION_META[spec.name];
  if (meta) return meta.category;
  if (spec.name.startsWith("nas.")) return "nas";
  if (spec.name.startsWith("compute.")) return "k3s";
  if (spec.name.startsWith("thermal.") || spec.name.startsWith("desktop.")) return "thermal";
  if (spec.name.startsWith("knowledge.") || spec.name.startsWith("ops.") || spec.name.startsWith("memfw.")) return "knowledge";
  return "machine";
}

export function translateCapability(cap: string): string {
  const key = cap.toLowerCase().trim();
  const map: Record<string, () => string> = {
    fanctl: () => tr("风扇控制"),
    k3s: () => tr("K3s 集群"),
    knowledge: () => tr("知识与向量库"),
    memfw: () => tr("记忆工作台"),
    ops: () => tr("全网运维"),
    thermal: () => tr("温控与电池"),
    fnos: () => tr("飞牛 NAS"),
  };
  return map[key] ? map[key]() : cap;
}

export function translateTier(tier: string): { label: string; toneCls: string } {
  const t = tier.toUpperCase();
  if (t === "L2") {
    return { label: tr("高危确认"), toneCls: "bg-[var(--u5-bad-soft)] text-[var(--u5-bad)]" };
  }
  if (t === "L1") {
    return { label: tr("受控操作"), toneCls: "bg-[var(--u5-warn-soft)] text-[var(--u5-warn)]" };
  }
  return { label: tr("安全查看"), toneCls: "bg-[var(--u5-ok-soft)] text-[var(--u5-ok)]" };
}

export function translateActor(actor: string): { label: string; isManualOrAi: boolean } {
  const raw = (actor || "").trim();
  const low = raw.toLowerCase();
  if (!low || low === "console" || low === "admin" || low === "web") {
    return { label: tr("网页控制台"), isManualOrAi: true };
  }
  if (low === "hub-updates") return { label: tr("系统更新巡检"), isManualOrAi: false };
  if (low === "hub-compute") return { label: tr("算力调度巡检"), isManualOrAi: false };
  if (low === "hub-energy") return { label: tr("功耗与能效巡检"), isManualOrAi: false };
  if (low === "hub-health" || low === "hub") return { label: tr("网关后台巡检"), isManualOrAi: false };
  if (low.startsWith("mcp") || low.startsWith("ai") || low.startsWith("token:")) {
    const clean = raw.replace(/^token:/i, "");
    return { label: tr("AI 代理（{0}）", clean), isManualOrAi: true };
  }
  if (low === "cli" || low.startsWith("hl")) {
    return { label: tr("命令行工具"), isManualOrAi: true };
  }
  return { label: raw, isManualOrAi: true };
}

export function translateStatus(status: string): { label: string; toneCls: string; dotCls: string; isError: boolean } {
  const s = (status || "").toLowerCase();
  if (s === "ok") {
    return {
      label: tr("成功"),
      toneCls: "text-[var(--u5-ok)]",
      dotCls: "bg-[var(--u5-ok)]",
      isError: false,
    };
  }
  if (s === "timeout") {
    return {
      label: tr("超时"),
      toneCls: "text-[var(--u5-warn)]",
      dotCls: "bg-[var(--u5-warn)]",
      isError: true,
    };
  }
  return {
    label: tr("失败"),
    toneCls: "text-[var(--u5-bad)]",
    dotCls: "bg-[var(--u5-bad)]",
    isError: true,
  };
}

export function translateSubTarget(sub: string): string {
  const low = sub.toLowerCase().trim();
  const map: Record<string, () => string> = {
    updates: () => tr("可更新包"),
    info: () => tr("系统信息"),
    uci: () => tr("路由配置"),
    pmset: () => tr("电源配置"),
    wsl: () => tr("WSL2 环境"),
    status: () => tr("状态巡检"),
    "low-power": () => tr("低功耗模式"),
    full: () => tr("全力模式"),
    standby: () => tr("磁盘待机"),
    reboot: () => tr("重启"),
    sleep: () => tr("休眠"),
    poweroff: () => tr("关机"),
    restart: () => tr("重启"),
    start: () => tr("启动"),
    stop: () => tr("停止"),
  };
  if (map[low]) return map[low]();
  if (low.startsWith("pid:")) return tr("进程 {0}", sub.slice(4));
  return sub;
}

export function resolveMachineLabel(id: string | undefined, hostNameMap: Record<string, string>): string {
  const key = (id || "").trim();
  if (!key) return tr("网关中枢");
  const low = key.toLowerCase();
  return hostNameMap[low] || hostNameMap[key] || key;
}

export function resolveHumanTarget(target: string | undefined, hostNameMap: Record<string, string>): string {
  const raw = (target || "").trim();
  if (!raw) return "";
  const slashIdx = raw.indexOf("/");
  if (slashIdx === -1) {
    return resolveMachineLabel(raw, hostNameMap);
  }
  const hostPart = raw.slice(0, slashIdx);
  const detailPart = raw.slice(slashIdx + 1);
  const hostName = resolveMachineLabel(hostPart, hostNameMap);
  const detailLabel = translateSubTarget(detailPart);
  return detailLabel ? tr("{0}（{1}）", hostName, detailLabel) : hostName;
}

export function formatHumanDuration(ms: number): string {
  if (!Number.isFinite(ms) || ms < 0) return "—";
  if (ms < 1000) return tr("{0} 毫秒", Math.round(ms));
  if (ms < 60_000) return tr("{0} 秒", (ms / 1000).toFixed(1));
  const min = Math.floor(ms / 60_000);
  const sec = Math.round((ms % 60_000) / 1000);
  return tr("{0} 分 {1} 秒", min, sec);
}

export function formatRelativeTime(tsMs: number, nowMs = Date.now()): string {
  if (!tsMs || tsMs <= 0) return "";
  const diffSec = Math.max(0, Math.floor((nowMs - tsMs) / 1000));
  if (diffSec < 45) return tr("刚刚");
  if (diffSec < 3600) return tr("{0} 分钟前", Math.floor(diffSec / 60));
  if (diffSec < 86_400) return tr("{0} 小时前", Math.floor(diffSec / 3600));
  const d = new Date(tsMs);
  const pad = (n: number) => String(n).padStart(2, "0");
  return `${d.getMonth() + 1}-${pad(d.getDate())} ${pad(d.getHours())}:${pad(d.getMinutes())}`;
}

export function formatSpokeRole(sp: SpokePresence, index: number): string {
  if (index === 0 || (typeof sp.priority === "number" && sp.priority <= 15)) {
    return tr("主执行通道");
  }
  return tr("备用执行通道");
}

export interface HumanAuditSummary {
  headline: string;
  targetLabel: string;
  actorLabel: string;
  executorLabel: string;
  isManualOrAi: boolean;
  tierInfo: { label: string; toneCls: string };
  statusInfo: { label: string; toneCls: string; dotCls: string; isError: boolean };
  durationLabel: string;
  timeLabel: string;
  exactTime: string;
}

export function compileAuditRecord(
  rec: ActionAuditRecord,
  hostNameMap: Record<string, string>,
  nowMs = Date.now(),
): HumanAuditSummary {
  const actionTitle = getActionHumanTitle(rec.action);
  const targetLabel = resolveHumanTarget(rec.target, hostNameMap);
  const actor = translateActor(rec.actor);
  const executorLabel = resolveMachineLabel(rec.spokeId, hostNameMap);
  const ts = rec.finishedAt || rec.createdAt || 0;
  const d = ts > 0 ? new Date(ts) : null;
  const pad = (n: number) => String(n).padStart(2, "0");
  const exactTime = d
    ? `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())} ${pad(d.getHours())}:${pad(d.getMinutes())}:${pad(d.getSeconds())}`
    : "—";

  return {
    headline: actionTitle,
    targetLabel,
    actorLabel: actor.label,
    executorLabel,
    isManualOrAi: actor.isManualOrAi,
    tierInfo: translateTier(rec.tier),
    statusInfo: translateStatus(rec.status),
    durationLabel: formatHumanDuration(rec.durationMs),
    timeLabel: formatRelativeTime(ts, nowMs),
    exactTime,
  };
}
