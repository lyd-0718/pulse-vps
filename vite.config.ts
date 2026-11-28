import { defineConfig } from "vite";
import react from "@vitejs/plugin-react";
import tailwindcss from "@tailwindcss/vite";

// Local dev proxies /api to a running PulseVPS Go server.
// Default: `pnpm dev:server` on 127.0.0.1:8080. Override with
// PULSE_API_TARGET=https://your-host to work against a remote control plane.
const apiTarget = process.env.PULSE_API_TARGET ?? "http://127.0.0.1:8080";

export default defineConfig({
  plugins: [react(), tailwindcss()],
  build: {
    outDir: "dist/client",
    emptyOutDir: true,
  },
  server: {
    proxy: {
      "/api": {
        target: apiTarget,
        changeOrigin: true,
        ws: true,
      },
      "/install.sh": {
        target: apiTarget,
        changeOrigin: true,
      },
    },
  },
});
