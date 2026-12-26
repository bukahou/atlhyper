import { defineConfig } from "vitest/config";
import path from "node:path";

// 在 Node 里跑，没有浏览器环境：测纯函数，少数把组件画成 HTML 字符串来看（react-dom/server）。
// 要点、要量的在真的浏览器里测（playwright.config.ts）。
export default defineConfig({
  test: {
    environment: "node",
    include: ["src/**/*.test.ts", "scripts/**/*.test.ts"],
  },
  resolve: {
    alias: { "@": path.resolve(__dirname, "src") },
  },
});
