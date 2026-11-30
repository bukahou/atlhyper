import type { Metadata } from "next";
import "@/ui/styles/app.css";
import "@/ui/styles/pages.css";
import { uiFontVariables } from "@/ui/fonts";
import { NextProviders } from "./(next)/providers";
import { NotFoundView } from "@/ui/states/NotFoundView";

/**
 * 全站没匹配上的地址（新旧两套根布局并存，没有共同的根布局，只能用全站 404）。
 * 返回 404 状态码；用新界面的样式，提供回总览与打开新界面两个出口。
 */
export const metadata: Metadata = {
  title: "404 · AtlHyper",
};

export default function GlobalNotFound() {
  return (
    <html lang="zh" data-theme="dark" suppressHydrationWarning className={uiFontVariables}>
      <body>
        <NextProviders>
          <NotFoundView />
        </NextProviders>
      </body>
    </html>
  );
}
