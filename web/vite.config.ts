import { defineConfig } from "vite";
import react from "@vitejs/plugin-react";

// In dev, proxy API and health calls to the Go server.
export default defineConfig({
  plugins: [react()],
  build: { outDir: "dist", emptyOutDir: false },
  server: {
    proxy: {
      "/api": "http://localhost:8080",
      "/healthz": "http://localhost:8080",
      "/readyz": "http://localhost:8080",
    },
  },
});
