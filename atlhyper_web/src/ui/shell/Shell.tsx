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
import { ConnectionBanner } from "@/ui/states/Connection";
import { Palette } from "./Palette";

export function Shell({ children }: { children: ReactNode }) {
  const [navOpen, setNavOpen] = useState(false);
  const [palette, setPalette] = useState(false);
  const pathname = usePathname();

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
        {children}
      </div>
      {palette && <Palette onClose={() => setPalette(false)} />}
    </div>
  );
}
