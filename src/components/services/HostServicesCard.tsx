import { tr, trServer } from "../../i18n/index.ts";
import { useCallback, useEffect, useState } from "react";
import { useDeferPageUpdate } from "../../engine/pageUpdate.ts";
import {
  bindHostService,
  deleteHostService,
  fetchHostServices,
  upsertHostService,
  type RegisteredService,
  type UpsertServicePayload,
} from "../../engine/servicesApi";
import type { ClientDevice } from "../../types/network";
import { DeviceIcon } from "../DeviceIcon";
import { HardwareGlyph } from "../HardwareGlyph";
import {
  IconArrowUpRight as ArrowUpRight,
  IconChevronDown as ChevronDown,
  IconPlus as Plus,
} from "../v5/KubaiIcons";
import { UniFiSelect } from "../v5/UniFiPrimitives";
import { errorText } from "../tools/toolsApi";
import { HostServiceForm } from "./HostServiceForm";

interface HostServicesCardProps {
  hostKind: "device" | "gateway";
  mac?: string;
  defaultIp?: string;
  compact: boolean;
  clients?: ClientDevice[];
}

function fmtUpdatedAt(ts: number): string {
  if (!ts) return "—";
  const d = new Date(ts * 1000);
  const pad = (n: number) => String(n).padStart(2, "0");
  return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())} ${pad(d.getHours())}:${pad(d.getMinutes())}`;
}

export function HostServicesCard({
  hostKind,
  mac,
  defaultIp,
  compact,
  clients,
}: HostServicesCardProps) {
  const [items, setItems] = useState<RegisteredService[]>([]);
  const [unassigned, setUnassigned] = useState<RegisteredService[]>([]);
  const [loading, setLoading] = useState(true);
  const [loadErr, setLoadErr] = useState<string | null>(null);
  const [editing, setEditing] = useState<RegisteredService | "new" | null>(null);
  const [expandedId, setExpandedId] = useState<string | null>(null);
  const [actionState, setActionState] = useState<{
    saving: boolean;
    confirmDeleteId: string | null;
    bindTarget: Record<string, string>;
    error: string | null;
  }>({ saving: false, confirmDeleteId: null, bindTarget: {}, error: null });

  useDeferPageUpdate(editing !== null || actionState.saving || actionState.confirmDeleteId !== null);

  const load = useCallback(
    async (signal?: AbortSignal) => {
      setLoading(true);
      setLoadErr(null);
      try {
        const res = await fetchHostServices(
          hostKind === "gateway" ? { hostKind: "gateway" } : { mac },
          signal,
        );
        if (signal?.aborted) return;
        setItems(res.services ?? []);
        if (hostKind === "gateway") {
          const pending = await fetchHostServices({ hostKind: "unassigned" }, signal);
          if (!signal?.aborted) setUnassigned(pending.services ?? []);
        } else {
          setUnassigned([]);
        }
      } catch (err) {
        if (signal?.aborted) return;
        setLoadErr(trServer(errorText(err)));
      } finally {
        if (!signal?.aborted) setLoading(false);
      }
    },
    [hostKind, mac],
  );

  useEffect(() => {
    setEditing(null);
    setExpandedId(null);
    setActionState({ saving: false, confirmDeleteId: null, bindTarget: {}, error: null });
    const ctrl = new AbortController();
    void load(ctrl.signal);
    return () => ctrl.abort();
  }, [load]);

  const handleSave = async (payload: UpsertServicePayload) => {
    setActionState((s) => ({ ...s, saving: true, error: null }));
    try {
      await upsertHostService(payload);
      setEditing(null);
      await load();
    } catch (err) {
      setActionState((s) => ({ ...s, error: trServer(errorText(err)) }));
    } finally {
      setActionState((s) => ({ ...s, saving: false }));
    }
  };

  const handleDelete = async (svc: RegisteredService) => {
    if (actionState.confirmDeleteId !== svc.id) {
      setActionState((s) => ({ ...s, confirmDeleteId: svc.id, error: null }));
      return;
    }
    setActionState((s) => ({ ...s, saving: true, error: null }));
    try {
      await deleteHostService(svc.id, svc.revision);
      setActionState((s) => ({ ...s, confirmDeleteId: null }));
      setExpandedId(null);
      await load();
    } catch (err) {
      setActionState((s) => ({ ...s, error: trServer(errorText(err)) }));
    } finally {
      setActionState((s) => ({ ...s, saving: false }));
    }
  };

  const handleBind = async (svc: RegisteredService) => {
    const chosen = actionState.bindTarget[svc.id];
    if (!chosen) return;
    setActionState((s) => ({ ...s, saving: true, error: null }));
    try {
      if (chosen === "gateway") {
        await bindHostService(svc.id, "gateway", "", svc.revision);
      } else {
        await bindHostService(svc.id, "device", chosen, svc.revision);
      }
      await load();
    } catch (err) {
      setActionState((s) => ({ ...s, error: trServer(errorText(err)) }));
    } finally {
      setActionState((s) => ({ ...s, saving: false }));
    }
  };

  const totalCount = items.length + unassigned.length;
  const bindOptions = [
    { value: "", label: tr("选择归属宿主机") },
    { value: "gateway", label: tr("主路由网关"), icon: <HardwareGlyph kind="gateway" size="xs" /> },
    ...(clients ?? [])
      .filter((c) => Boolean(c.mac))
      .map((c) => ({
        value: c.mac,
        label: `${c.alias || c.name} (${c.ip})`,
        icon: <DeviceIcon kind={c.kind} size={20} dim={!c.online} />,
      })),
  ];

  const renderRow = (svc: RegisteredService, isPending: boolean) => {
    const isOpen = expandedId === svc.id;
    const endpoint = `${svc.proto.toUpperCase()} / ${svc.port}${svc.path ? ` ${svc.path}` : ""}`;
    const displayIp = svc.resolvedIp || svc.ip;
    return (
      <div key={svc.id} className="py-2.5 first:pt-0 last:pb-0">
        <div className="flex items-center justify-between gap-2">
          <button
            type="button"
            onClick={() => {
              setExpandedId(isOpen ? null : svc.id);
              setActionState((s) => ({ ...s, confirmDeleteId: null, error: null }));
            }}
            className="flex min-w-0 flex-1 items-center gap-2 text-left"
          >
            <ChevronDown
              size={14}
              className={`shrink-0 text-[var(--u5-ink-3)] transition-transform ${isOpen ? "rotate-0" : "-rotate-90"}`}
            />
            <div className="min-w-0 flex-1">
              <div className="flex flex-wrap items-center gap-1.5">
                <span className="truncate text-[length:var(--u5-fs-base)] font-medium text-[var(--u5-ink)]">
                  {svc.name}
                </span>
                {svc.ipDrifted && (
                  <span className="u5-badge bg-[var(--u5-warn-soft)] text-[var(--u5-warn)]">
                    {tr("地址已变更")}
                  </span>
                )}
                {isPending && (
                  <span className="u5-badge bg-[var(--u5-warn-soft)] text-[var(--u5-warn)]">
                    {tr("待确认归属")}
                  </span>
                )}
              </div>
              <div className="u5-mono mt-0.5 truncate text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
                {endpoint}
                {(svc.ipDrifted || isPending) && displayIp ? `  ${displayIp}` : ""}
              </div>
            </div>
          </button>

          {svc.openUrl && (
            <a
              href={svc.openUrl}
              target="_blank"
              rel="noopener noreferrer"
              aria-label={tr("打开 {0}", svc.name)}
              title={svc.openUrl}
              className="u5-btn u5-btn-ghost u5-btn-icon shrink-0"
            >
              <ArrowUpRight size={14} />
            </a>
          )}
        </div>

        {isOpen && (
          <div className="mt-2.5 flex flex-col gap-2.5 border-t border-[var(--u5-hairline)] pt-2.5 pl-5 text-[length:var(--u5-fs-sm)]">
            <div className="flex flex-wrap gap-x-4 gap-y-1 text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
              <span className="u5-mono">{displayIp || "—"}</span>
              <span>{svc.source === "agent" ? tr("来源 Agent ({0})", svc.updatedBy) : tr("来源 手动")}</span>
              <span className="u5-mono">{fmtUpdatedAt(svc.updatedAt)}</span>
            </div>
            {svc.note && <div className="text-[var(--u5-ink-2)] [overflow-wrap:anywhere]">{svc.note}</div>}

            {isPending && clients && (
              <div className="flex flex-wrap items-center gap-2">
                <UniFiSelect
                  ariaLabel={tr("归属宿主机")}
                  value={actionState.bindTarget[svc.id] ?? ""}
                  onChange={(val) =>
                    setActionState((s) => ({ ...s, bindTarget: { ...s.bindTarget, [svc.id]: val } }))
                  }
                  options={bindOptions}
                />
                <button
                  type="button"
                  disabled={actionState.saving || !actionState.bindTarget[svc.id]}
                  onClick={() => void handleBind(svc)}
                  className="u5-btn u5-btn-secondary"
                >
                  {tr("绑定")}
                </button>
              </div>
            )}

            <div className="flex flex-wrap items-center justify-end gap-2">
              {!isPending && (
                <button
                  type="button"
                  disabled={actionState.saving}
                  onClick={() => {
                    setEditing(svc);
                    setExpandedId(null);
                  }}
                  className="u5-btn u5-btn-secondary"
                >
                  {tr("编辑")}
                </button>
              )}
              <button
                type="button"
                disabled={actionState.saving}
                onClick={() => void handleDelete(svc)}
                className={`u5-btn ${actionState.confirmDeleteId === svc.id ? "u5-btn-danger-solid" : "u5-btn-danger"}`}
              >
                {actionState.confirmDeleteId === svc.id ? tr("确认删除") : tr("删除")}
              </button>
            </div>
          </div>
        )}
      </div>
    );
  };

  return (
    <section className="u5-m-card flex flex-col gap-3 p-4 md:border md:border-[var(--u5-hairline)] md:shadow-none">
      <div className="flex items-center justify-between gap-2">
        <div className="flex items-center gap-2">
          <span className="text-[length:var(--u5-fs-md)] font-semibold text-[var(--u5-ink)]">
            {tr("宿主机服务")}
          </span>
          {totalCount > 0 && (
            <span className="u5-mono text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">{totalCount}</span>
          )}
        </div>
        {editing === null && (
          <button
            type="button"
            onClick={() => {
              setEditing("new");
              setActionState((s) => ({ ...s, error: null, confirmDeleteId: null }));
            }}
            className="u5-btn u5-btn-secondary"
          >
            <Plus size={13} />
            <span>{tr("登记服务")}</span>
          </button>
        )}
      </div>

      {editing !== null && (
        <HostServiceForm
          key={editing === "new" ? "new" : editing.id}
          hostKind={hostKind}
          mac={mac}
          defaultIp={defaultIp}
          compact={compact}
          initial={editing === "new" ? null : editing}
          saving={actionState.saving}
          error={actionState.error}
          onSubmit={handleSave}
          onCancel={() => {
            setEditing(null);
            setActionState((s) => ({ ...s, error: null }));
          }}
        />
      )}

      {actionState.error && editing === null && (
        <div role="alert" className="text-[length:var(--u5-fs-sm)] text-[var(--u5-bad)]">
          {actionState.error}
        </div>
      )}

      {loading ? (
        <div className="py-1 text-[length:var(--u5-fs-sm)] text-[var(--u5-ink-3)]">{tr("读取中…")}</div>
      ) : loadErr ? (
        <div className="flex items-center justify-between gap-2 text-[length:var(--u5-fs-sm)] text-[var(--u5-bad)]">
          <span>{loadErr}</span>
          <button type="button" onClick={() => void load()} className="u5-btn u5-btn-secondary">
            {tr("重试")}
          </button>
        </div>
      ) : totalCount === 0 ? (
        editing === null && (
          <div className="py-1 text-[length:var(--u5-fs-sm)] text-[var(--u5-ink-3)]">{tr("暂未登记服务")}</div>
        )
      ) : (
        <div className="divide-y divide-[var(--u5-hairline)]">
          {items.map((svc) => renderRow(svc, false))}
          {unassigned.map((svc) => renderRow(svc, true))}
        </div>
      )}
    </section>
  );
}
