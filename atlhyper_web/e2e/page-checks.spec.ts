/** 每页都跑的那几项检查自己有效：各给一段不合格的和一段合格的，前者量得出、后者不误报 */
import { addProbe, unnamedControls, type PageProbe } from "./support/page-checks";
import { leakedCodes, leftoverChinese } from "./support/wording";
import { expect, test } from "@playwright/test";

const CUT = "display:block;width:60px;overflow:hidden;white-space:nowrap";
const STUCK = "position:sticky;left:0;margin:0;line-height:20px";
const CASES: { check: Exclude<keyof PageProbe, "words">; name: string; bad: string; good: string }[] = [
  { check: "sideways", name: "整页要左右滚", bad: '<div style="width:3000px">wide</div>', good: '<div style="overflow:auto"><div style="width:3000px">wide</div></div>' },
  { check: "cut", name: "截断没有省略号", bad: `<b style="${CUT}">a very long title</b>`, good: "<b>a very long title</b>" },
  { check: "cut", name: "有省略号、悬停没有全文", bad: `<b style="${CUT};text-overflow:ellipsis">a very long title</b>`, good: `<b title="a very long title" style="${CUT};text-overflow:ellipsis">a very long title</b>` },
  { check: "cut", name: "数被截掉（有全文也不行）", bad: `<b title="1,043 / 2.31%" style="${CUT};text-overflow:ellipsis">1,043 / 2.31%</b>`, good: "<b>1,043 / 2.31%</b>" },
  { check: "spilling", name: "字伸到卡片外面", bad: '<div class="card" style="width:60px;white-space:nowrap">a very long title</div>', good: '<div class="card">a very long title</div>' },
  { check: "overlapping", name: "两段字压在一起", bad: '<p style="margin:0">first line</p><p style="margin:-14px 0 0">second line</p>', good: "<p>first line</p><p>second line</p>" },
  { check: "overlapping", name: "粘住的一列没有底色，字从底下透出来", bad: `<p style="${STUCK}">who</p><p style="margin:-20px 0 0">scrolled under</p>`, good: `<p style="${STUCK};background:#fff">who</p><p style="margin:-20px 0 0">scrolled under</p>` },
  { check: "stretched", name: "图里的字被拉长", bad: '<svg viewBox="0 0 100 100" preserveAspectRatio="none" width="600" height="100"><text y="50">12:00</text></svg>', good: '<svg width="600" height="100"><text y="50">12:00</text></svg>' },
  { check: "switchesWithoutText", name: "开关旁边没有字", bad: '<section><p>text above</p><button role="switch" aria-label="only missing" style="display:block">&#8203;</button></section>', good: '<label><button role="switch" aria-label="only missing"></button> only missing</label>' },
  { check: "mouseOnly", name: "只有鼠标能点", bad: '<div style="cursor:pointer">pick</div>', good: '<div style="cursor:pointer" tabindex="0">pick</div>' },
  { check: "faint", name: "字和底色太接近", bad: '<p style="background:#fff;color:#ddd">faint</p>', good: '<p style="background:#fff;color:#333">clear</p>' },
];

for (const { check, name, bad, good } of CASES) {
  test(name, async ({ page }) => {
    await addProbe(page);
    const measure = async (html: string) => {
      // 装在真的页面里量：setContent 不会触发 addInitScript
      await page.goto("/theme-boot.js");
      await page.evaluate((h) => (document.body.innerHTML = h), html);
      return page.evaluate((c) => window.pageProbe[c](3), check);
    };
    expect(await measure(good)).toEqual([]);
    expect(await measure(bad)).toHaveLength(1);
  });
}

test("没有名字的按钮、输入框、链接", async ({ page }) => {
  await page.setContent('<button><svg width="8" height="8"></svg></button><input type="text"><a href="/x"><img src="data:," alt=""></a>');
  expect(await unnamedControls(page)).toHaveLength(3);
  await page.setContent('<button aria-label="close"></button><label>Name <input type="text"></label><a href="/x">open</a>');
  expect(await unnamedControls(page)).toEqual([]);
});

test("露出的代码、没填的占位、漏翻的中文", () => {
  expect(leakedCodes(["rate_limited", "slo.none", "剩 {pct}%", "undefined 次", "GET /orders/{orderId}", "正常"])).toEqual(["rate_limited", "slo.none", "剩 {pct}%", "undefined 次"]);
  expect(leftoverChinese(["这段时间没有请求", "この時間帯のリクエストはありません", "checkout"])).toEqual(["这段时间没有请求"]);
});
