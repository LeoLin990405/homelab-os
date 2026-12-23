import { fileURLToPath } from "node:url";
import { defineConfig, mergeConfig } from "vite";
import base from "../vite.config.ts";

// The same app with a made-up home in front of it. The normal build never sees this folder.
export default mergeConfig(base, defineConfig({
  root: fileURLToPath(new URL("..", import.meta.url)),
  build: { outDir: "dist-demo", emptyOutDir: true },
  plugins: [{
    name: "homelab-demo",
    transformIndexHtml: {
      order: "pre",
      handler: (html: string) => html
        .replace("<title>HomeLab</title>", '<title>HomeLab OS Demo</title>\n    <meta name="description" content="HomeLab OS live demo with made-up data" />')
        .replace('<script type="module" src="/src/main.tsx">', '<script type="module" src="/demo/boot.ts"></script>\n    <script type="module" src="/src/main.tsx">'),
    },
  }],
}));
