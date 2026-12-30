/** 机器页的一格：格子之间只留窄窄一条，图铺到格子边上。仪表、曲线都装在里面，一排几格由外面的 Tiles 定 */
import type { ReactNode } from "react";

export function Tiles({ children, className, cols }: { children: ReactNode; className?: string; cols?: string }) {
  return <div className={`mg-grid${className ? ` ${className}` : ""}`} style={cols ? ({ "--mg-cols": cols } as React.CSSProperties) : undefined}>{children}</div>;
}

export function Tile({ title, aside, className, children }: { title: ReactNode; aside?: ReactNode; className?: string; children: ReactNode }) {
  return (
    <section className={`mg-cell${className ? ` ${className}` : ""}`}>
      <header>
        <h2>{title}</h2>
        {aside}
      </header>
      {children}
    </section>
  );
}
