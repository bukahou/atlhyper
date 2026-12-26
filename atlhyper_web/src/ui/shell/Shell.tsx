"use client";

/**
 * 新界面的外壳：左侧栏 + 顶栏 + 内容区（12 栏网格）。⌘K 打开面板；窄屏时侧栏收起、顶栏出菜单按钮。
 */
import { useEffect, useState, type ReactNode } from "react";
import { usePathname } from "next/navigation";
import { Sidebar } from "./Sidebar";
import { Topbar } from "./Topbar";
import { RangeRetentionNote } from "./RangeRetentionNote";
import { NarrowRangeBar } from "./RangeFilter";
import { useI18n } from "@/i18n/context";
import { useCurrentCluster } from "@/hooks/useCurrentCluster";
import { ConnectionBanner } from "@/ui/states/Connection";
import { NoClusterPage } from "@/ui/states/NoCluster";
import { NoTelemetryPage, useNoTelemetry } from "@/ui/states/NoTelemetry";
import { needsCluster, needsTelemetry } from "./nav";
import { Palette } from "./Palette";

/** 正文的锚点（跳到正文） */
const CONTENT = "content";

export function Shell({ children }: { children: ReactNode }) {
  const [navOpen, setNavOpen] = useState(false);
  const [palette, setPalette] = useState(false);
  const { t } = useI18n();
  const pathname = usePathname();
  // 集群列表取到了、一个都没有：每一块各说一遍不如整页说一次
  const { hasCluster, listLoaded } = useCurrentCluster();
  const noCluster = listLoaded && !hasCluster && needsCluster(pathname);
  const noTelemetry = useNoTelemetry() && needsTelemetry(pathname);

  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if ((e.metaKey || e.ctrlKey) && e.key.toLowerCase() === "k") {
        e.preventDefault();
        setPalette(true);
      }
    };
    document.addEventListener("keydown", onKey);
    return () => document.removeEventListener("keydown", onKey);
  }, []);

  // 换页时收起窄屏菜单
  const [lastPath, setLastPath] = useState(pathname);
  if (pathname !== lastPath) {
    setLastPath(pathname);
    setNavOpen(false);
  }

  return (
    <div className={`app${navOpen ? " navopen" : ""}`}>
      {/* 键盘：每页不用先走完侧栏与顶栏才到正文 */}
      <a
        className="skip"
        href={`#${CONTENT}`}
        onClick={(e) => {
          e.preventDefault();
          document.getElementById(CONTENT)?.focus();
        }}
      >
        {t.ui.shell.skipToContent}
      </a>
      <aside className="side">
        <Sidebar />
      </aside>
      {navOpen && <div className="nav-scrim" onClick={() => setNavOpen(false)} />}
      <div className="main">
        <header className="top">
          <Topbar onMenu={() => setNavOpen((o) => !o)} onPalette={() => setPalette(true)} />
        </header>
        <ConnectionBanner />
        <RangeRetentionNote />
        <NarrowRangeBar />
        <div id={CONTENT} tabIndex={-1}>{noCluster ? <NoClusterPage /> : noTelemetry ? <NoTelemetryPage /> : children}</div>
      </div>
      {palette && <Palette onClose={() => setPalette(false)} />}
    </div>
  );
}
