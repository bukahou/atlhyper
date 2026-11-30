import type { Metadata } from "next";
import { Geist, Geist_Mono, Noto_Sans_SC } from "next/font/google";
import "@/ui/styles/app.css";
import "@/ui/styles/pages.css";
import { NextProviders } from "./providers";

// 字体在构建时下载、随站点提供，运行时浏览器不连 Google
const geist = Geist({ subsets: ["latin"], variable: "--font-geist", display: "swap" });
const geistMono = Geist_Mono({ subsets: ["latin"], variable: "--font-geist-mono", display: "swap" });
const notoSansSC = Noto_Sans_SC({ weight: ["400", "500", "700"], variable: "--font-noto-sc", display: "swap", preload: false });

export const metadata: Metadata = {
  title: "AtlHyper",
  description: "AtlHyper：从现象一环一环追到源头的监控平台",
};

/** 新界面的根布局：不引入旧界面的 globals.css 与 Provider，两套样式互不影响 */
export default function NextRootLayout({ children }: { children: React.ReactNode }) {
  return (
    <html lang="zh" data-theme="dark" suppressHydrationWarning className={`${geist.variable} ${geistMono.variable} ${notoSansSC.variable}`}>
      <body>
        <NextProviders>{children}</NextProviders>
      </body>
    </html>
  );
}
