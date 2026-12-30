/**
 * 每一页都要过的检查，在浏览器里量真实的位置与样式。每项返回不合格的地方（写明是哪段文字、哪个元素），空 = 合格。
 */
import type { Page } from "@playwright/test";

/** 装进页面里的一组量法；只用浏览器自带的接口 */
function installProbe() {
  type Rect = { left: number; right: number; top: number; bottom: number };

  const describe = (el: Element) => `<${el.tagName.toLowerCase()}${typeof el.className === "string" && el.className ? ` class="${el.className}"` : ""}>`;
  const shown = (el: Element) => el.checkVisibility({ opacityProperty: true, visibilityProperty: true });

  /** 看得见的每一段文字与它在屏幕上占的位置 */
  function* texts(): Generator<{ text: string; el: Element; rects: Rect[] }> {
    const walker = document.createTreeWalker(document.body, NodeFilter.SHOW_TEXT);
    for (let n = walker.nextNode(); n; n = walker.nextNode()) {
      const el = n.parentElement;
      const text = n.textContent?.trim() ?? "";
      if (!el || !text || ["SCRIPT", "STYLE", "TITLE", "OPTION"].includes(el.tagName.toUpperCase()) || !shown(el)) continue;
      const range = document.createRange();
      range.selectNodeContents(n);
      const rects = [...range.getClientRects()].filter((r) => r.width > 0 && r.height > 0);
      if (rects.length > 0) yield { text, el, rects };
    }
  }

  /** 整页能不能左右滚 */
  const sideways = () => {
    const extra = document.documentElement.scrollWidth - document.documentElement.clientWidth;
    if (extra <= 0) return [];
    const limit = document.documentElement.clientWidth;
    const widest = [...document.body.querySelectorAll("*")].filter((el) => shown(el) && el.getBoundingClientRect().right > limit + 1).slice(0, 3);
    return [`整页比窗口宽 ${extra}px：${widest.map(describe).join("、")}`];
  };

  /** 要横着滚才看得全的表：手机上一行分几行写，电脑上列放得下 */
  const sidewaysTables = () =>
    [...document.querySelectorAll(".tblwrap")]
      .filter((el) => shown(el) && el.scrollWidth > el.clientWidth + 1)
      .map((el) => `「${el.querySelector("[role=table]")?.getAttribute("aria-label") ?? ""}」宽 ${el.scrollWidth}px，只看得到 ${el.clientWidth}px`);

  /** 宽屏上正文没有铺满：最靠右的一块离正文的右边还有多远 */
  const unfilled = () => {
    const main = document.querySelector<HTMLElement>("main.content");
    if (!main) return [];
    const edge = main.getBoundingClientRect().right - parseFloat(getComputedStyle(main).paddingRight);
    const right = Math.max(0, ...[...main.querySelectorAll(".card, .mg-cell, .tblwrap")].filter(shown).map((el) => el.getBoundingClientRect().right));
    const found = right > 0 && edge - right > 8 ? [`右边空着 ${Math.round(edge - right)}px`] : [];
    const width = main.getBoundingClientRect().width;
    return width < 2000 ? [...found, `正文只有 ${Math.round(width)}px 宽`] : found;
  };

  /** 把指针移上去看不看得到全文：自己或外面几层有 title（移上去才加的也算） */
  const hinted = (el: Element) => {
    el.dispatchEvent(new PointerEvent("pointerover", { bubbles: true }));
    return hasHint(el);
  };
  const hasHint = (el: Element) => el.closest("[title]:not([title=''])") !== null || el.closest("svg g:has(> title), text:has(> title)") !== null;

  /** 一个数、一个时刻：去掉数字与标点后最多剩一个单位。截掉尾巴意思就变了，悬停有全文也不行 */
  const isFigure = (text: string) => /\d/.test(text) && text.replace(/[\d\s.,:%/+\-·°<>≥≤≈]/g, "").length <= 3;

  /** 被挡掉一截的文字：没有省略号，或者有省略号却看不到全文；数不许截 */
  const cut = () => {
    const found: string[] = [];
    for (const { text, el, rects } of texts()) {
      for (let box: Element | null = el; box && box !== document.body; box = box.parentElement) {
        const style = getComputedStyle(box);
        const [x, y] = [style.overflowX, style.overflowY];
        const b = box.getBoundingClientRect();
        // 只给读屏器看的字（缩成一个点）不算
        if (b.width <= 1 || b.height <= 1) break;
        const sides = (x === "hidden" || x === "clip") && rects.some((r) => r.right > b.right + 1.5 || r.left < b.left - 1.5);
        const below = (y === "hidden" || y === "clip") && rects.some((r) => r.top + r.bottom > 2 * b.bottom + 1);
        if (sides || below) {
          const ellipsis = style.textOverflow === "ellipsis" || style.webkitLineClamp !== "none";
          if (isFigure(text)) found.push(`数「${text}」被${describe(box)}截掉一截`);
          else if (!ellipsis) found.push(`「${text}」被${describe(box)}切断，没有省略号`);
          else if (!hinted(el)) found.push(`「${text}」以省略号结尾，悬停看不到全文 ${describe(box)}`);
          break;
        }
        // 能滚的容器：滚得到就不算被挡
        if ([x, y].some((o) => o === "auto" || o === "scroll")) break;
      }
    }
    return [...new Set(found)];
  };

  /** 字伸到了所在卡片的外面 */
  const spilling = () => {
    const found = new Set<string>();
    for (const { text, el, rects } of texts()) {
      const card = el.closest(".card");
      // 抽屉写在卡片里、画在最上层，不算在卡片外面
      if (!card || card.contains(el.closest("[role=dialog]"))) continue;
      const edge = card.getBoundingClientRect();
      for (const r of rects.map((rect) => visiblePart(el, rect))) if (r.right > r.left && r.bottom > r.top && (r.right > edge.right + 1 || r.left < edge.left - 1)) found.add(`「${text}」伸出卡片 ${Math.round(Math.max(r.right - edge.right, edge.left - r.left))}px`);
    }
    return [...found];
  };

  /** 图里的字被横着或竖着拉过 */
  const stretched = () =>
    [...document.querySelectorAll<SVGTextElement>("svg text")]
      .filter((el) => shown(el) && el.textContent)
      .flatMap((el) => {
        const m = el.getScreenCTM();
        if (!m) return [];
        const ratio = Math.hypot(m.a, m.b) / Math.hypot(m.c, m.d);
        return Math.abs(ratio - 1) > 0.02 ? [`图里的「${el.textContent}」宽高比变成 ${ratio.toFixed(2)}`] : [];
      });

  /** 被外面几层挡掉之后还看得见的那一块 */
  const visiblePart = (el: Element, rect: Rect): Rect => {
    let { left, right, top, bottom } = rect;
    for (let box: Element | null = el; box && box !== document.body; box = box.parentElement) {
      const style = getComputedStyle(box);
      if (style.overflowX === "visible" && style.overflowY === "visible") continue;
      const b = box.getBoundingClientRect();
      [left, right, top, bottom] = [Math.max(left, b.left), Math.min(right, b.right), Math.max(top, b.top), Math.min(bottom, b.bottom)];
    }
    return { left, right, top, bottom };
  };

  /** 两段字互相压住（只比同一层里的；浮层盖住下面的不算） */
  const overlapping = () => {
    // .skip（跳到正文）平时固定在窗口上方之外：滚动时正文会经过那个位置，看不见，不算叠在一起
    // 横着滚时留在左边的那一列（粘住的、有底色）：别的字从它底下过，看不见，也不算
    const stuck = (el: Element): Element | null => {
      for (let at: Element | null = el; at; at = at.parentElement) {
        const style = getComputedStyle(at);
        if (style.position === "sticky" && rgba(style.backgroundColor)[3] === 1) return at;
      }
      return null;
    };
    const layer = (el: Element) => el.closest("[role=dialog], .top, .side, .pop, .drawer, .skip") ?? stuck(el) ?? document.body;
    const boxes = [...texts()].flatMap(({ text, el, rects }) => rects.map((r) => ({ text, el, r: visiblePart(el, r), layer: layer(el) }))).filter(({ r }) => r.right > r.left && r.bottom > r.top);
    boxes.sort((a, b) => a.r.top - b.r.top);
    const found = new Set<string>();
    boxes.forEach((a, i) => {
      for (let j = i + 1; j < boxes.length && boxes[j].r.top < a.r.bottom; j++) {
        const b = boxes[j];
        if (a.el === b.el || a.layer !== b.layer) continue;
        const wide = Math.min(a.r.right, b.r.right) - Math.max(a.r.left, b.r.left);
        const tall = Math.min(a.r.bottom, b.r.bottom) - b.r.top;
        if (wide > 3 && tall > 0.4 * Math.min(a.r.bottom - a.r.top, b.r.bottom - b.r.top)) found.add(`「${a.text.slice(0, 40)}」与「${b.text.slice(0, 40)}」叠在一起`);
      }
    });
    return [...found];
  };

  /** 开关旁边（同一行）有没有字说明它管什么 */
  const switchesWithoutText = () => {
    const words = [...texts()].flatMap(({ rects }) => rects);
    return [...document.querySelectorAll('[role="switch"], input[type="checkbox"]')]
      .filter(shown)
      .filter((el) => {
        const own = el.getBoundingClientRect();
        const box = (el.closest("label, [role=row], li, section, form, .card") ?? document.body).getBoundingClientRect();
        return !words.some((r) => r.top < own.bottom && r.bottom > own.top && r.left >= box.left && r.right <= box.right + 1);
      })
      .map((el) => `开关旁边没有字：${describe(el)} ${el.getAttribute("aria-label") ?? ""}`);
  };

  /** 只有鼠标能点的：样子是手形，键盘却走不到（外面几层也没有能停的）。data-mouse-twin = 同一个动作在旁边另有键盘走得到的一处 */
  const mouseOnly = () => {
    const reachable = "a[href], button, input, select, textarea, label, summary, [tabindex]:not([tabindex='-1'])";
    const hand = (el: Element) => getComputedStyle(el).cursor === "pointer";
    return [...document.querySelectorAll("body *")]
      .filter((el) => hand(el) && !(el.parentElement && hand(el.parentElement)) && shown(el) && !el.closest(`${reachable}, [data-mouse-twin]`))
      .map((el) => `键盘走不到：${describe(el)} ${(el.textContent ?? "").trim().slice(0, 30)}`);
  };

  type Rgba = [number, number, number, number];
  const canvas = document.createElement("canvas").getContext("2d", { willReadFrequently: true })!;
  const colors = new Map<string, Rgba>();
  const rgba = (css: string): Rgba => {
    let c = colors.get(css);
    if (!c) {
      canvas.clearRect(0, 0, 1, 1);
      canvas.fillStyle = css;
      canvas.fillRect(0, 0, 1, 1);
      const [r, g, b, a] = canvas.getImageData(0, 0, 1, 1).data;
      c = [r, g, b, a / 255];
      colors.set(css, c);
    }
    return c;
  };
  const over = (top: Rgba, under: Rgba): Rgba => [0, 1, 2].map((i) => top[i] * top[3] + under[i] * (1 - top[3])).concat(1) as Rgba;
  const luminance = ([r, g, b]: Rgba) => [r, g, b].map((v) => v / 255).map((v) => (v <= 0.04045 ? v / 12.92 : ((v + 0.055) / 1.055) ** 2.4)).reduce((sum, v, i) => sum + v * [0.2126, 0.7152, 0.0722][i], 0);

  /** 字和底色太接近，看不清（对比度低于 least；停用的不算） */
  const faint = (least: number) => {
    const found = new Map<string, string>();
    for (const { text, el } of texts()) {
      if (el.closest(":disabled, [aria-disabled=true]")) continue;
      const layers: Rgba[] = [];
      let opacity = 1;
      let unknown = false;
      for (let box: Element | null = el; box; box = box.parentElement) {
        const style = getComputedStyle(box);
        opacity *= Number(style.opacity);
        if (style.backgroundImage !== "none") unknown = true;
        const bg = rgba(style.backgroundColor);
        if (bg[3] > 0) layers.push(bg);
        if (bg[3] >= 0.999) break;
      }
      // 底是渐变、图片，或字画在图形上：算不准，不判
      if (unknown || el instanceof SVGElement) continue;
      const back = layers.reduceRight<Rgba>((under, top) => over(top, under), [255, 255, 255, 1]);
      const ink = rgba(getComputedStyle(el).color);
      const front = over([ink[0], ink[1], ink[2], ink[3] * opacity], back);
      const [a, b] = [luminance(front), luminance(back)].sort((x, y) => y - x);
      const ratio = (a + 0.05) / (b + 0.05);
      if (ratio < least) found.set(`${el.className}|${ratio.toFixed(1)}`, `「${text.slice(0, 30)}」对比度只有 ${ratio.toFixed(2)} ${describe(el)}`);
    }
    return [...found.values()];
  };

  const words = () => [...texts()].map(({ text }) => text);

  Object.assign(window, { pageProbe: { sideways, sidewaysTables, unfilled, cut, spilling, overlapping, stretched, switchesWithoutText, mouseOnly, faint, words } });
}

export interface PageProbe {
  sideways: () => string[];
  sidewaysTables: () => string[];
  unfilled: () => string[];
  cut: () => string[];
  spilling: () => string[];
  overlapping: () => string[];
  stretched: () => string[];
  switchesWithoutText: () => string[];
  mouseOnly: () => string[];
  faint: (least: number) => string[];
  words: () => string[];
}

declare global {
  interface Window {
    pageProbe: PageProbe;
  }
}

export const addProbe = (page: Page) => page.addInitScript(installProbe);

/** 按钮、链接、输入框没有名字（按读屏器的算法：文字、aria-label、title、关联的 label） */
export async function unnamedControls(page: Page): Promise<string[]> {
  const NAMED = /^\s*- (button|link|checkbox|switch|radio|textbox|searchbox|combobox|slider|spinbutton|tab|menuitem)(?: \[[^\]]*\])*(?::.*)?$/;
  const tree = await page.locator("body").ariaSnapshot();
  return tree
    .split("\n")
    .filter((line) => NAMED.test(line))
    .map((line) => `没有名字：${line.trim()}`);
}
