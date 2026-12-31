import { useCallback, useEffect, useState } from "react";
import { tr } from "../../i18n/index.ts";
import {
  adoptDiscoveredMachine,
  fetchDiscoveredMachines,
  setDiscoveryAutoRegister,
  setDiscoveryIgnored,
  type DiscoveredMachineItem,
} from "../../engine/api/controlPlaneApi";

type GroupId = "desktop" | "nas" | "router" | "k3s" | "vps" | "family" | "other";

interface AdoptFormState {
  key: string;
  name: string;
  group: GroupId;
  power: "always-on" | "on-demand";
}

function guessGroupId(suggestedGroup: string): GroupId {
  const s = (suggestedGroup || "").toLowerCase();
  if (s.includes("nas")) return "nas";
  if (s.includes("k3s")) return "k3s";
  if (s.includes("vps")) return "vps";
  if (s.includes("路由") || s.includes("router")) return "router";
  if (s.includes("其他") || s.includes("other")) return "other";
  return "desktop";
}

export function DiscoveryPanel() {
  const [items, setItems] = useState<DiscoveredMachineItem[]>([]);
  const [autoReg, setAutoReg] = useState(false);
  const [loading, setLoading] = useState(false);
  const [panelUi, setPanelUi] = useState({ expanded: false, showAll: false });
  const { expanded, showAll } = panelUi;
  const [form, setForm] = useState<AdoptFormState | null>(null);
  const [busyKey, setBusyKey] = useState<string | null>(null);
  const [msg, setMsg] = useState<string | null>(null);

  const groupChoices: Array<{ id: GroupId; label: string }> = [
    { id: "desktop", label: tr("桌面与分身") },
    { id: "nas", label: tr("NAS 与存储") },
    { id: "router", label: tr("路由与网络") },
    { id: "k3s", label: tr("K3s 集群") },
    { id: "vps", label: tr("云端 VPS") },
    { id: "family", label: tr("家庭终端与手机") },
    { id: "other", label: tr("其他节点") },
  ];

  const load = useCallback(async () => {
    setLoading(true);
    try {
      const res = await fetchDiscoveredMachines();
      setItems(res.items ?? []);
      setAutoReg(Boolean(res.autoRegisterClients));
    } catch (err) {
      console.warn("Failed to load discovered machines", err);
    } finally {
      setLoading(false);
    }
  }, []);

  useEffect(() => {
    void load();
  }, [load]);

  const activeItems = items.filter((i) => !i.ignored);
  const recommended = activeItems.filter((i) => i.priority === "recommended");
  const visible = showAll ? items : recommended;

  if (!loading && items.length === 0) return null;

  const startAdopt = (item: DiscoveredMachineItem) => {
    const g = guessGroupId(item.suggestedGroup);
    setForm({
      key: item.key,
      name: item.name,
      group: g,
      power: g === "nas" || g === "router" ? "always-on" : "on-demand",
    });
    setMsg(null);
  };

  const confirmAdopt = async (item: DiscoveredMachineItem) => {
    if (!form) return;
    setBusyKey(item.key);
    setMsg(null);
    try {
      const extraIps = item.interfaces
        .map((x) => x.ip)
        .filter((ip): ip is string => Boolean(ip && ip !== item.primaryIp));
      const extraMacs = item.interfaces
        .map((x) => x.mac)
        .filter((m): m is string => Boolean(m && m !== item.primaryMac));
      const tags: string[] = [];
      if (form.group === "nas" || form.group === "router" || form.group === "k3s" || form.group === "vps") {
        tags.push(form.group);
      }

      await adoptDiscoveredMachine({
        id: item.suggestedId,
        name: form.name.trim() || item.name,
        role: item.suggestedRole,
        group: form.group,
        host: item.primaryIp,
        mac: item.primaryMac,
        extraIps,
        extraMacs,
        os: item.os,
        powerMode: form.power,
        tags,
      });
      setForm(null);
      setMsg(tr("已纳管 {0}，稍候自动完成首轮探活", form.name.trim() || item.name));
      await load();
    } catch (err) {
      setMsg(err instanceof Error ? err.message : tr("操作失败"));
    } finally {
      setBusyKey(null);
    }
  };

  const toggleIgnore = async (item: DiscoveredMachineItem) => {
    setBusyKey(item.key);
    try {
      await setDiscoveryIgnored(item.key, !item.ignored);
      await load();
    } catch (err) {
      setMsg(err instanceof Error ? err.message : tr("操作失败"));
    } finally {
      setBusyKey(null);
    }
  };

  const toggleAutoReg = async () => {
    setBusyKey("autoreg");
    setMsg(null);
    try {
      const next = !autoReg;
      const res = await setDiscoveryAutoRegister(next);
      setAutoReg(Boolean(res.autoRegisterClients));
      setMsg(next ? tr("已开启新入网设备自动注册（含手机与新路由器）") : tr("已关闭自动注册"));
    } catch (err) {
      setMsg(err instanceof Error ? err.message : tr("操作失败"));
    } finally {
      setBusyKey(null);
    }
  };

  return (
    <section className="flex flex-col gap-2.5 rounded-[var(--u5-r-sm)] border border-[var(--u5-hairline)] bg-[var(--u5-surface)] px-4 py-3">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <button
          type="button"
          onClick={() => setPanelUi((s) => ({ ...s, expanded: !s.expanded }))}
          className="flex items-center gap-2 text-left"
        >
          <span className={`h-2 w-2 rounded-full ${recommended.length > 0 ? "bg-[var(--u5-blue)]" : "bg-[var(--u5-ink-3)]"}`} />
          <span className="text-[length:var(--u5-fs-sm)] font-semibold text-[var(--u5-ink)]">
            {tr("自动发现家庭设备")}
          </span>
          <span className="u5-mono u5-badge bg-[var(--u5-selected)] text-[var(--u5-blue)]">
            {tr("建议纳管 {0}", recommended.length)}
          </span>
          <span className="u5-mono text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
            {tr("未纳管总计 {0}", activeItems.length)}
          </span>
          <span className="text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
            {expanded ? "▾" : "▸"}
          </span>
        </button>

        <div className="flex flex-wrap items-center gap-2.5 text-[length:var(--u5-fs-xs)]">
          <button
            type="button"
            disabled={busyKey !== null}
            onClick={() => void toggleAutoReg()}
            className={`u5-badge u5-tactile ${
              autoReg
                ? "bg-[var(--u5-ok-soft)] text-[var(--u5-ok)]"
                : "bg-[var(--u5-subtle)] text-[var(--u5-ink-3)]"
            }`}
          >
            {autoReg ? tr("新设备自动注册: 已开启") : tr("新设备自动注册: 已关闭")}
          </button>
          {expanded && (
            <button
              type="button"
              onClick={() => setPanelUi((s) => ({ ...s, showAll: !s.showAll }))}
              className="text-[var(--u5-ink-2)] hover:text-[var(--u5-ink)]"
            >
              {showAll ? tr("仅看建议纳管") : tr("显示普通终端与已忽略 ({0})", items.length)}
            </button>
          )}
          <button
            type="button"
            disabled={loading}
            onClick={() => void load()}
            className="text-[var(--u5-blue)] hover:underline disabled:opacity-50"
          >
            {loading ? tr("扫描中...") : tr("重新扫描")}
          </button>
        </div>
      </div>

      {msg && <div className="text-[length:var(--u5-fs-xs)] text-[var(--u5-ok)]">{msg}</div>}

      {expanded && (
        <div className="divide-y divide-[var(--u5-hairline)] border-t border-[var(--u5-hairline)]">
          {visible.length === 0 ? (
            <div className="py-3 text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
              {tr("当前没有待纳管的主机，点击「显示普通终端与已忽略」可查看手机和 IoT 设备。")}
            </div>
          ) : (
            visible.map((item) => {
              const isForm = form?.key === item.key;
              return (
                <div key={item.key} className="flex flex-col gap-2 py-2.5">
                  <div className="flex flex-wrap items-center justify-between gap-2">
                    <div className="flex min-w-0 flex-wrap items-center gap-2">
                      <span className={`h-2 w-2 shrink-0 rounded-full ${item.online ? "bg-[var(--u5-ok)]" : "bg-[var(--u5-offline)]"}`} />
                      <span className="truncate text-[length:var(--u5-fs-sm)] font-medium text-[var(--u5-ink)]">
                        {item.name}
                      </span>
                      {item.suggestedRole && (
                        <span className="u5-badge bg-[var(--u5-subtle)] text-[var(--u5-ink-2)]">
                          {item.suggestedRole}
                        </span>
                      )}
                      {item.interfaces.length >= 2 && (
                        <span className="u5-mono u5-badge bg-[var(--u5-selected)] text-[var(--u5-blue)]">
                          {tr("{0} 网口", item.interfaces.length)}
                        </span>
                      )}
                      <span className="u5-mono text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]" title={item.primaryMac || undefined}>
                        {item.primaryIp}
                        {item.os ? ` · ${item.os}` : ""}
                        {item.vendor ? ` · ${item.vendor}` : ""}
                      </span>
                    </div>

                    <div className="flex shrink-0 items-center gap-1.5">
                      {!item.ignored && (
                        <button
                          type="button"
                          disabled={busyKey !== null}
                          onClick={() => (isForm ? setForm(null) : startAdopt(item))}
                          className="u5-btn u5-btn-primary h-[24px] px-2.5 text-[length:var(--u5-fs-xs)]"
                        >
                          {isForm ? tr("取消") : tr("一键纳管")}
                        </button>
                      )}
                      <button
                        type="button"
                        disabled={busyKey !== null}
                        onClick={() => void toggleIgnore(item)}
                        className="u5-btn u5-btn-secondary h-[24px] px-2 text-[length:var(--u5-fs-xs)]"
                      >
                        {item.ignored ? tr("恢复发现") : tr("忽略")}
                      </button>
                    </div>
                  </div>

                  {item.interfaces.length > 1 && (
                    <div className="flex flex-wrap gap-2 pl-4 u5-mono text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
                      {item.interfaces.map((iface, idx) => (
                        <span key={`${item.key}-if-${idx}`} className="rounded bg-[var(--u5-subtle)] px-1.5 py-0.5">
                          {iface.label}: {iface.ip || iface.mac}
                        </span>
                      ))}
                    </div>
                  )}

                  {isForm && form && (
                    <div className="flex flex-wrap items-center gap-2 rounded-[var(--u5-r-xs)] bg-[var(--u5-subtle)] p-2.5 text-[length:var(--u5-fs-xs)]">
                      <input
                        type="text"
                        value={form.name}
                        onChange={(e) => setForm({ ...form, name: e.target.value })}
                        placeholder={tr("显示名称")}
                        className="u5-input h-[26px] w-[160px] rounded-[var(--u5-r-xs)] border border-[var(--u5-border)] bg-[var(--u5-surface)] px-2 text-[var(--u5-ink)]"
                      />
                      <select
                        value={form.group}
                        onChange={(e) => setForm({ ...form, group: e.target.value as GroupId })}
                        className="h-[26px] rounded-[var(--u5-r-xs)] border border-[var(--u5-border)] bg-[var(--u5-surface)] px-2 text-[var(--u5-ink)]"
                      >
                        {groupChoices.map((g) => (
                          <option key={g.id} value={g.id}>{g.label}</option>
                        ))}
                      </select>
                      <select
                        value={form.power}
                        onChange={(e) => setForm({ ...form, power: e.target.value as "always-on" | "on-demand" })}
                        className="h-[26px] rounded-[var(--u5-r-xs)] border border-[var(--u5-border)] bg-[var(--u5-surface)] px-2 text-[var(--u5-ink)]"
                      >
                        <option value="always-on">{tr("常驻在线")}</option>
                        <option value="on-demand">{tr("按需开机")}</option>
                      </select>
                      <button
                        type="button"
                        disabled={busyKey !== null}
                        onClick={() => void confirmAdopt(item)}
                        className="u5-btn u5-btn-primary h-[26px] px-3"
                      >
                        {busyKey === item.key ? tr("纳管中...") : tr("确认纳管")}
                      </button>
                    </div>
                  )}
                </div>
              );
            })
          )}
        </div>
      )}
    </section>
  );
}
