import { defineConfig, loadEnv } from "vite";
import react from "@vitejs/plugin-react";
import tailwindcss from "@tailwindcss/vite";

// Local dev proxies /api to a running PulseVPS Go server.
// Default: `pnpm dev:server` on 127.0.0.1:8080. Override with
// PULSE_API_TARGET=https://your-host to work against a remote control plane.
export default defineConfig(({ mode }) => {
  const env = loadEnv(mode, ".", "");
  const apiTarget = env.PULSE_API_TARGET || "http://127.0.0.1:8080";

  return {
    plugins: [react(), tailwindcss()],
    resolve: {
      alias: {
        "@": decodeURIComponent(new URL("./src", import.meta.url).pathname),
      },
    },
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
  };
});
