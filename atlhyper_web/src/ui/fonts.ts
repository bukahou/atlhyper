/**
 * 新界面的字体（构建时下载、随站点提供，运行时浏览器不连 Google）。新界面根布局与全站 404 共用。
 */
import { Geist, Geist_Mono, Noto_Sans_SC } from "next/font/google";

const geist = Geist({ subsets: ["latin"], variable: "--font-geist", display: "swap" });
const geistMono = Geist_Mono({ subsets: ["latin"], variable: "--font-geist-mono", display: "swap" });
const notoSansSC = Noto_Sans_SC({ weight: ["400", "500", "700"], variable: "--font-noto-sc", display: "swap", preload: false });

/** 放在 <html> 上的类名：三个字体变量 */
export const uiFontVariables = `${geist.variable} ${geistMono.variable} ${notoSansSC.variable}`;
