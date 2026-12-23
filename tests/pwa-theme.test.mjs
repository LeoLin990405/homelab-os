import test from "node:test";
import assert from "node:assert/strict";
import fs from "node:fs";
import path from "node:path";
import { resolveDark, THEME_SURFACE } from "../src/utils/theme.ts";

const ROOT = path.resolve(import.meta.dirname, "..");

test("PWA manifest, icons, service worker, and theme sync contracts", () => {
  // Theme resolution logic
  assert.equal(resolveDark("system", true), true);
  assert.equal(resolveDark("system", false), false);
  assert.equal(resolveDark("dark", false), true);
  assert.equal(resolveDark("light", true), false);
  assert.equal(THEME_SURFACE.dark.topbar, "#121316");
  assert.equal(THEME_SURFACE.light.topbar, "#ffffff");
  assert.equal(THEME_SURFACE.dark.app, "#0d0e11");
  assert.equal(THEME_SURFACE.light.app, "#f4f5f7");

  // Manifest validation & icon files on disk
  const manifestPath = path.join(ROOT, "public/manifest.json");
  const manifestRaw = fs.readFileSync(manifestPath, "utf8");
  assert.doesNotMatch(manifestRaw, /\u00b7/);
  const manifest = JSON.parse(manifestRaw);
  assert.equal(manifest.display, "standalone");
  assert.equal(manifest.start_url, "/");
  assert.ok(Array.isArray(manifest.icons) && manifest.icons.length >= 3);
  for (const icon of manifest.icons) {
    const file = path.join(ROOT, "public", icon.src.replace(/^\//, ""));
    assert.ok(fs.existsSync(file), `missing PWA icon: ${icon.src}`);
    assert.ok(fs.statSync(file).size > 1000, `PWA icon too small: ${icon.src}`);
  }
  assert.ok(fs.existsSync(path.join(ROOT, "public/apple-touch-icon.png")));

  // index.html pre-paint theme bootstrap & iOS PWA tags
  const html = fs.readFileSync(path.join(ROOT, "index.html"), "utf8");
  assert.match(html, /rel="manifest" href="\/manifest\.json"/);
  assert.match(html, /viewport-fit=cover/);
  assert.match(html, /name="apple-mobile-web-app-capable" content="yes"/);
  assert.match(html, /name="apple-mobile-web-app-status-bar-style" content="default"/);
  assert.match(html, /root\.style\.colorScheme/);
  assert.doesNotMatch(html, /root\.style\.backgroundColor/);

  // sw.js never intercepts /api/
  const sw = fs.readFileSync(path.join(ROOT, "public/sw.js"), "utf8");
  assert.match(sw, /pathname\.startsWith\("\/api\/"\)\) return/);
  assert.match(sw, /request\.mode === "navigate"/);
});
