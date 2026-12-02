import type { Metadata } from "next";
import "@/ui/styles/app.css";
import "@/ui/styles/pages.css";
import { uiFontVariables } from "@/ui/fonts";
import { THEME_BOOT_SRC } from "@/ui/theme-boot";
import { NextProviders } from "./providers";

export const metadata: Metadata = {
  title: "AtlHyper",
  description: "AtlHyper：从现象一环一环追到源头的监控平台",
};

/** 根布局：样式、字体、Provider（主题、语言、取数、会话） */
export default function RootLayout({ children }: { children: React.ReactNode }) {
  return (
    <html lang="zh" data-theme="dark" suppressHydrationWarning className={uiFontVariables}>
      <head>
        {/* 同步加载：要在首次绘制前设好主题，不能 async / defer（文件很小、同源） */}
        {/* eslint-disable-next-line @next/next/no-sync-scripts -- 阻塞到主题设好正是目的 */}
        <script src={THEME_BOOT_SRC} />
      </head>
      <body>
        <NextProviders>{children}</NextProviders>
      </body>
    </html>
  );
}
