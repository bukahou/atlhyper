/**
 * 新界面的字体：Geist / Geist Mono 来自字体包（构建不连外网，随站点提供）。
 * 中文、日文不打包字体，按 <html lang> 回落到系统字体（见 styles/app.css 的 --f-cjk）：
 * 中文字体里的日文汉字是中文字形，所以两种语言各排各的顺序。新界面根布局与全站 404 共用。
 */
import { GeistMono } from "geist/font/mono";
import { GeistSans } from "geist/font/sans";

/** 放在 <html> 上的类名：两个字体变量。等宽的那个变量不用，样式里直接写字体名 GeistMono（为什么见 styles/app.css 的 --f-mono） */
export const uiFontVariables = `${GeistSans.variable} ${GeistMono.variable}`;
