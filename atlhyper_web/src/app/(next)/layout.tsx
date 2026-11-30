import type { Metadata } from "next";
import "@/ui/styles/app.css";
import "@/ui/styles/pages.css";
import { uiFontVariables } from "@/ui/fonts";
import { NextProviders } from "./providers";

export const metadata: Metadata = {
  title: "AtlHyper",
  description: "AtlHyper：从现象一环一环追到源头的监控平台",
};

/** 新界面的根布局：不引入旧界面的 globals.css 与 Provider，两套样式互不影响 */
export default function NextRootLayout({ children }: { children: React.ReactNode }) {
  return (
    <html lang="zh" data-theme="dark" suppressHydrationWarning className={uiFontVariables}>
      <body>
        <NextProviders>{children}</NextProviders>
      </body>
    </html>
  );
}
