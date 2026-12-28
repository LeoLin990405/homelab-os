/**
 * Homelab OS Semantic Ontology Layer (Single Source of Truth)
 *
 * Maps raw technical identifiers (interfaces, services, processes, mounts,
 * ports, proxy groups, job statuses, structured telemetry fields) into plain
 * human-readable concepts and filters out low-signal kernel/probe noise.
 */

export * from "./network.ts";
export * from "./system.ts";
export * from "./compute.ts";
export * from "./fields.ts";
export * from "./memory.ts";
