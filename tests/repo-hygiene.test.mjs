import test from "node:test";
import assert from "node:assert/strict";
import { execFileSync } from "node:child_process";
import { existsSync, readFileSync } from "node:fs";
import { fileURLToPath } from "node:url";

// The repository must not describe anybody's real home. Site data belongs in site.json.
const root = fileURLToPath(new URL("..", import.meta.url));
const files = execFileSync("git", ["ls-files", "-co", "--exclude-standard", "-z"], { cwd:root, encoding:"utf8" })
  .split("\0")
  .filter(name => name && !/\.(png|ico|woff2?|gz|mmdb)$|pnpm-lock\.yaml$|go\.sum$/.test(name) && existsSync(root + name));

// Unicast, globally assigned addresses are real hardware. 02:… and friends are made up.
const isRealMac = mac => {
  const bytes = mac.toLowerCase().split(/[:-]/).map(part => parseInt(part, 16));
  return (bytes[0] & 3) === 0 && new Set(bytes).size > 3 && !/^(00:00:|00:11:22|aa:bb)|:00:00:..$/i.test(mac);
};

test("no hardware MAC, unusual 192.168 address, personal path or mailbox is committed", () => {
  const found = [];
  for (const name of files) {
    readFileSync(root + name, "utf8").split("\n").forEach((line, index) => {
      const report = what => found.push(`${name}:${index + 1} ${what}`);
      for (const [mac] of line.matchAll(/\b[0-9a-f]{2}(?:[:-][0-9a-f]{2}){5}\b/gi)) if (isRealMac(mac)) report("MAC");
      if (/\b192\.168\.(?!0\.|1\.|10\.)\d+\.\d+/.test(line)) report("LAN address");
      for (const [, domain] of line.matchAll(/\b[\w.+-]+@([a-z0-9-]+(?:\.[a-z0-9-]+)*\.[a-z]{2,})\b/gi)) {
        if (!/(^|\.)(example|example\.(com|org|net)|test|invalid|local)$|^(libssh\.org|openssh\.com)$/.test(domain) && !/\.(go|mod|js|ts|sh)$/.test(domain)) report("mailbox " + domain);
      }
      if (/\/Users\/[a-z]|\/home\/[a-z]+\//i.test(line) && name !== "tests/repo-hygiene.test.mjs") report("personal path");
    });
  }
  assert.deepEqual(found, []);
});

test("deployment samples only use reserved names and addresses", () => {
  const caddy = readFileSync(root + "deploy/Caddyfile", "utf8");
  assert.match(caddy, /http:\/\/\{\$HL_GATEWAY_IP\} \{\n\tredir https:/, "plain HTTP may only redirect");
  for (const name of files.filter(file => file.startsWith("deploy/") && !file.endsWith(".sh"))) {
    const text = readFileSync(root + name, "utf8");
    for (const [address] of text.matchAll(/\b\d{1,3}(?:\.\d{1,3}){3}\b/g)) assert.match(address, /^(127\.|192\.0\.2\.|0\.0\.0\.0)/, name);
    for (const [, domain] of text.matchAll(/@([a-z0-9.-]+\.[a-z]+)/gi)) assert.match(domain, /\.example$/, name);
  }
});

// A locally administered prefix is random per device: it identifies one owner's phone, not a vendor.
test("the vendor table only lists globally assigned prefixes", () => {
  const table = readFileSync(root + "src/data/ouiDatabase.ts", "utf8");
  const prefixes = [...table.matchAll(/"([0-9A-F]{2}):[0-9A-F]{2}:[0-9A-F]{2}"/g)];
  assert.ok(prefixes.length > 20);
  assert.deepEqual(prefixes.filter(([, first]) => parseInt(first, 16) & 3).map(([prefix]) => prefix), []);
});

test("private site files stay out of git", () => {
  for (const name of ["site.json", "agent/site.json", "auth.json", "api-tokens.json", "host-services.json", "aliases.json", "client-models.json", "floorplan-layout.json", "deploy/.env", "marketing/x"]) {
    execFileSync("git", ["check-ignore", "-q", "--no-index", name], { cwd: root });
  }
});
