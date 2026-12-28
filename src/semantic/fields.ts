import { tr } from "../i18n/index.ts";

const FIELD_GLOSSARY: Record<string, () => string> = {
  online: () => tr("在线状态"),
  status: () => tr("状态"),
  host: () => tr("目标主机"),
  node: () => tr("节点"),
  source: () => tr("来源"),
  spokeId: () => tr("执行通道"),
  durationMs: () => tr("耗时(毫秒)"),
  updatedAt: () => tr("更新时间"),
  total: () => tr("总数"),
  count: () => tr("数量"),
  warnings: () => tr("告警数"),
  errors: () => tr("异常数"),
  healthy: () => tr("健康状态"),
  memPct: () => tr("内存占用"),
  cpuPct: () => tr("CPU 占用"),
  tempC: () => tr("温度"),
  memory: () => tr("记忆库"),
  knowledge: () => tr("知识库"),
  vector: () => tr("向量流水线"),
  docs: () => tr("文档数"),
  memories: () => tr("有效记忆"),
  candidates: () => tr("待审候选"),
  conversations: () => tr("会话数"),
};

export function resolveFieldLabel(key: string): string {
  return FIELD_GLOSSARY[key] ? FIELD_GLOSSARY[key]() : key;
}
