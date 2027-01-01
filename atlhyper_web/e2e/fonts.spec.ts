/**
 * 字体的先后。笼统的名字（monospace、sans-serif……）后面写什么都轮不到：它自己就有中文，而中文 Windows 上 monospace 是点阵的宋体。
 * 所以中文、日文的字体要写在第一个笼统的名字前面。
 */
import { paths } from "@/lib/paths";
import { expect, test } from "./support/test";

const GENERIC = ["serif", "sans-serif", "monospace", "cursive", "fantasy", "system-ui", "ui-serif", "ui-sans-serif", "ui-monospace", "ui-rounded"];
/** 三种系统上自带的，各至少一种 */
const CJK = { zh: ["PingFang SC", "Noto Sans SC", "Microsoft YaHei", "Noto Sans CJK SC"], ja: ["Hiragino Sans", "Noto Sans JP", "Yu Gothic UI", "Noto Sans CJK JP"] } as const;

for (const language of ["zh", "ja"] as const) {
  test.describe(language, () => {
    test.use({ language });

    test("每一处有字的地方，中文、日文字体都在笼统的名字前面；等宽的先用自己带的那一种", async ({ page, app }) => {
      await app.open(paths.home());
      const { used, mono, own } = await page.evaluate(() => {
        const names = (el: Element) => getComputedStyle(el).fontFamily.split(",").map((n) => n.trim().replace(/^["']|["']$/g, ""));
        const withText = [...document.body.querySelectorAll("*")].filter((el) => !["SCRIPT", "STYLE", "NOSCRIPT"].includes(el.tagName) && [...el.childNodes].some((n) => n.nodeType === Node.TEXT_NODE && n.textContent?.trim()));
        const probe = document.body.appendChild(Object.assign(document.createElement("span"), { className: "mono", textContent: "42 毫秒" }));
        const mono = names(probe);
        probe.remove();
        return { used: [...new Set(withText.map((el) => names(el).join("|")))], mono, own: [...document.fonts].map((f) => f.family.replace(/["']/g, "")) };
      });
      expect(used.length).toBeGreaterThan(1); // 至少有正文与等宽两种，不然等于没看
      for (const list of [...used.map((u) => u.split("|")), mono]) {
        const generic = list.findIndex((name) => GENERIC.includes(name));
        const before = generic < 0 ? list : list.slice(0, generic);
        for (const name of CJK[language]) expect(before, list.join(", ")).toContain(name);
      }
      expect(own).toContain(mono[0]); // 随站点提供的那一种还叫这个名字
      expect(mono[0]).toBe("GeistMono");
    });
  });
}
