import { readFileSync } from "node:fs";
import path from "node:path";
import { describe, expect, it } from "vitest";
import { THEME_BOOT_SRC, UI_THEME_STORAGE_KEY } from "./theme-boot";

const script = readFileSync(path.resolve(__dirname, "../../public", THEME_BOOT_SRC.slice(1)), "utf8");

function boot(stored: string | null | Error): string | undefined {
  const root = { dataset: {} as Record<string, string> };
  const storage = {
    getItem: (key: string) => {
      if (stored instanceof Error) throw stored;
      return key === UI_THEME_STORAGE_KEY ? stored : null;
    },
  };
  new Function("localStorage", "document", script)(storage, { documentElement: root });
  return root.dataset.theme;
}

describe("public/theme-boot.js", () => {
  it("选过浅色（与 theme.tsx 同一个存储键）：首次绘制前就是浅色", () => expect(boot("light")).toBe("light"));
  it("没选过或乱值：深色（默认）", () => {
    expect(boot(null)).toBe("dark");
    expect(boot("blue")).toBe("dark");
  });
  it("读不到 localStorage（隐私模式等）：不改，留给页面的默认值", () => expect(boot(new Error("denied"))).toBeUndefined());
});
