import { svelte } from "@sveltejs/vite-plugin-svelte";
import { fileURLToPath } from "node:url";
import { defineConfig } from "vite";

// The dashboard as in ../vite.config.ts, but with the Wails runtime
// replaced by runtime-mock.ts, which serves the fake data of fixtures.ts.
export default defineConfig({
  root: fileURLToPath(new URL("..", import.meta.url)),
  plugins: [svelte()],
  resolve: {
    alias: { "@wailsio/runtime": fileURLToPath(new URL("runtime-mock.ts", import.meta.url)) },
  },
  server: { port: 5174, strictPort: true },
});
