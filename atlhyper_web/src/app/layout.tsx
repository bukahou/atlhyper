import type { Metadata } from "next";
import "@/ui/styles/app.css";
import "@/ui/styles/pages.css";
import "@/ui/styles/programs.css";
import "@/ui/styles/machines.css";
import "@/ui/styles/infra.css";
import "@/ui/styles/middleware.css";
import "@/ui/styles/services.css";
import "@/ui/styles/identity.css";
import "@/ui/styles/map.css";
import "@/ui/styles/traces.css";
import "@/ui/styles/slo.css";
import "@/ui/styles/environment.css";
import "@/ui/styles/glance.css";
import "@/ui/styles/stack.css";
import "@/ui/styles/settings.css";
import "@/ui/styles/logs.css";
import "@/ui/styles/members.css";
import { uiFontVariables } from "@/ui/fonts";
import { THEME_BOOT_SRC } from "@/ui/theme-boot";
import { NextProviders } from "./providers";

// 网页描述跟着界面语言走，写在 providers 里（服务端不知道看的人用哪种语言）
export const metadata: Metadata = {
  title: "AtlHyper",
  // 图标放在 public/、在这里写明：放在 app/ 下时 Next 把 icon.png 与 icon.svg 当成同一个，两个地址给的是同一份内容
  icons: {
    icon: [
      { url: "/icon.png", sizes: "512x512", type: "image/png" },
      { url: "/icon.svg", sizes: "any", type: "image/svg+xml" },
    ],
    apple: { url: "/apple-icon.png", sizes: "180x180", type: "image/png" },
  },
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
