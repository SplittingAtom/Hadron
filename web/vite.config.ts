import path from "path"
import { defineConfig } from "vite"
import react from "@vitejs/plugin-react"
import tailwindcss from "@tailwindcss/vite"
import { buildId, releaseNotes } from "./build/plugins"

export default defineConfig({
  plugins: [react(), tailwindcss(), releaseNotes(), buildId()],
  resolve: {
    alias: {
      "@": path.resolve(__dirname, "./src"),
    },
  },
  server: {
    port: 18882,
    proxy: {
      "/api": {
        target: "http://api:18881",
        changeOrigin: true,
      },
      "/auth": {
        target: "http://api:18881",
        changeOrigin: true,
      },
      "/health": {
        target: "http://api:18881",
        changeOrigin: true,
      },
    },
  },
})
