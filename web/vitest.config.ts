import path from "path"
import { defineConfig } from "vitest/config"

export default defineConfig({
  resolve: {
    alias: {
      "@": path.resolve(__dirname, "./src"),
    },
  },
  test: {
    include: ["src/**/*.test.{ts,tsx}"],
    coverage: {
      provider: "v8",
      reporter: ["text-summary", "lcov"],
      // Every source file is reported, tested or not, so CI can measure the
      // coverage of new code. components/ui is vendored shadcn output.
      include: ["src/**/*.{ts,tsx}"],
      // src/test holds helpers that only the tests run.
      exclude: ["src/components/ui/**", "src/**/*.test.{ts,tsx}", "src/test/**", "src/main.tsx"],
    },
  },
})
