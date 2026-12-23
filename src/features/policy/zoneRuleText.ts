import { trServer } from "../../i18n/index.ts";
import type { ZoneFirewallRule } from "../../engine/policy6Api.ts";

// Built-in rules have fixed ids. Names of the user's own rules stay as written.
const BUILT_IN_RULE = /^zbf-(?:iot-(?:int-(?:est|ha|drop)|vpn-drop|ext-lim|gw-lim)|vpn-int-ok|ext-gw-drop)$/;

export function displayZoneRuleName(rule: Pick<ZoneFirewallRule, "id" | "name" | "action">): string {
  if (!BUILT_IN_RULE.test(rule.id)) return rule.name;
  return trServer(rule.action === "limit" ? rule.name.replace(/^禁止/, "限制") : rule.name);
}

export function displayProtoPort(rule: Pick<ZoneFirewallRule, "id" | "protoPort">): string {
  return BUILT_IN_RULE.test(rule.id) ? trServer(rule.protoPort) : rule.protoPort;
}
