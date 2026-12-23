import { defineConfig } from "vite";
import react from "@vitejs/plugin-react";
import tailwindcss from "@tailwindcss/vite";

export default defineConfig({
  plugins: [react(), tailwindcss()],
  build: {
    rollupOptions: {
      output: {
        // Cache the stable framework independently from frequent console releases.
        manualChunks(id) {
          if (/\/node_modules\/(react|react-dom|scheduler)\//.test(id)) return "react-runtime";
        },
      },
    },
  },
  server: {
    host: "0.0.0.0",
    port: 4180,
  },
  preview: {
    host: "0.0.0.0",
    port: 4180,
  },
});
