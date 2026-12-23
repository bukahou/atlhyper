import type { Metadata } from "next";
import "@/ui/styles/app.css";
import "@/ui/styles/pages.css";
import { defaultLanguage } from "@/i18n/language-preference";
import { ROOT_TEXTS } from "@/i18n/locales/root-texts";
import { uiFontVariables } from "@/ui/fonts";
import { THEME_BOOT_SRC } from "@/ui/theme-boot";
import { NextProviders } from "./providers";

export const metadata: Metadata = {
  title: "AtlHyper",
  // 服务端不知道看的人用哪种语言，先写默认语言的；页面起来后由 providers 换成界面语言的
  description: ROOT_TEXTS[defaultLanguage].description,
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
