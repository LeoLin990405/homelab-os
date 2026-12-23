/** Compares proxy group names without their leading emoji and without case. */
export function groupKey(name: string) {
  return name.replace(/^[^\p{L}\p{N}]+/u, "").trim().toLowerCase();
}
