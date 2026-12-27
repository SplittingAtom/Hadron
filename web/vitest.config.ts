import path from "path"
import { defineConfig } from "vitest/config"
import { releaseNotes } from "./build/plugins"

export default defineConfig({
  // The real notes are compiled for the tests too, so an invalid note fails them.
  plugins: [releaseNotes()],
  resolve: {
    alias: {
      "@": path.resolve(__dirname, "./src"),
    },
  },
  test: {
    include: ["src/**/*.test.{ts,tsx}", "build/**/*.test.ts"],
    coverage: {
      provider: "v8",
      reporter: ["text-summary", "lcov"],
      // Every source file is reported, tested or not, so CI can measure the
      // coverage of new code. components/ui is vendored shadcn output.
      include: ["src/**/*.{ts,tsx}", "build/**/*.ts"],
      // src/test holds helpers that only the tests run.
      exclude: ["src/components/ui/**", "src/**/*.test.{ts,tsx}", "build/**/*.test.ts", "src/**/*.d.ts", "src/test/**", "src/main.tsx"],
    },
  },
})
