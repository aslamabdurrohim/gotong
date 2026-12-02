import { defineConfig } from "vite";
import { fileURLToPath } from "node:url";
import wails from "@wailsio/runtime/plugins/vite";

// Two builds of the same UI:
//   desktop (default): Wails app, calls Go directly.
//   web (vite build --mode web): served by gotong-server for phones and
//   browsers; calls the server's HTTP API. Output goes into core/webui so
//   gotong-server can embed it.
export default defineConfig(({ mode }) => {
  const web = mode === "web";
  const runtime = web ? "./src/runtime-web.js" : "./src/runtime-wails.js";
  return {
    server: {
      host: "127.0.0.1",
      port: Number(process.env.WAILS_VITE_PORT) || 9245,
      strictPort: true,
    },
    resolve: {
      alias: { "gotong-runtime": fileURLToPath(new URL(runtime, import.meta.url)) },
    },
    plugins: web ? [] : [wails("./bindings")],
    build: web ? { outDir: "../core/webui/ui/dist", emptyOutDir: true } : {},
  };
});
