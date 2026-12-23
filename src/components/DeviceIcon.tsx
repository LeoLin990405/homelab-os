import { HardwareGlyph, type GlyphKind } from "./HardwareGlyph";
import { IconLaptop } from "./v5/KubaiIcons";
import { inferDeviceKind } from "../engine/normalize/clientsAndPorts";
import { useTelemetrySlice, type TelemetryState } from "../store/telemetryStore";
import type { ClientDevice, DeviceKind } from "../types/network";

const indexes = new WeakMap<readonly ClientDevice[], Map<string, DeviceKind>>();

/** Kinds by MAC, address and name, built once per client list. */
function kindIndex(clients: readonly ClientDevice[]): Map<string, DeviceKind> {
  let index = indexes.get(clients);
  if (!index) {
    index = new Map();
    for (const c of clients) {
      if (c.name) index.set(c.name, c.kind);
      if (c.alias) index.set(c.alias, c.kind);
      if (c.ip) index.set(c.ip, c.kind);
      if (c.mac) index.set(c.mac.toUpperCase(), c.kind);
    }
    indexes.set(clients, index);
  }
  return index;
}

/** Traffic of the router itself is listed under its own addresses and label. */
function isRouter(ip: string, name: string, router: TelemetryState["snap"]["router"]): boolean {
  if (ip && [router.gatewayIp, "127.0.0.1", "::1"].includes(ip)) return true;
  return /主路由|main router/i.test(name);
}

/** What the name says it is. `pc-tower` is the catch-all there, so it says nothing. */
function namedKind(name: string, mac: string, ip: string): DeviceKind | undefined {
  const kind = inferDeviceKind(name, "", mac, ip);
  return kind === "pc-tower" ? undefined : kind;
}

/**
 * The picture of a device, for every place that names one. Give `kind` when it is
 * at hand; otherwise the MAC, address or name finds it, and what the name says is the last resort.
 * A device nobody can identify gets a plain outline rather than a wrong picture.
 */
export function DeviceIcon({ kind, mac = "", ip = "", name = "", size = 22, dim = false }: {
  kind?: DeviceKind;
  mac?: string;
  ip?: string;
  name?: string;
  size?: number;
  dim?: boolean;
}) {
  const known = useTelemetrySlice((s: TelemetryState): GlyphKind | undefined => {
    if (kind) return kind;
    const index = kindIndex(s.snap.clients);
    return index.get(mac.toUpperCase()) ?? index.get(ip) ?? index.get(name) ?? (isRouter(ip, name, s.snap.router) ? "gateway" : undefined);
  });
  const shown = known ?? namedKind(name, mac, ip);
  return (
    <span
      aria-hidden="true"
      className={`inline-flex shrink-0 items-center justify-center ${dim ? "opacity-50" : ""}`}
      style={{ width: size, height: size }}
    >
      {shown ? (
        <span className="inline-flex shrink-0" style={{ transform: `scale(${size / 28})` }}>
          <HardwareGlyph kind={shown} size="xs" />
        </span>
      ) : (
        <IconLaptop size={Math.round(size * 0.7)} className="text-[var(--u5-ink-3)]" />
      )}
    </span>
  );
}
