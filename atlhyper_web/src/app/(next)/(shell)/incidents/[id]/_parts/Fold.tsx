/**
 * 事件页底下收起的一块：标题与一句说明一直看得到，点开看内容。
 * 锚点放在内容里：点页内链接过来时浏览器自己把它展开
 */
import type { ReactNode } from "react";

export function Fold({ id, title, aside, children }: { id?: string; title: ReactNode; aside?: ReactNode; children: ReactNode }) {
  return (
    <details className="if-fold">
      <summary>
        {title}
        {aside}
      </summary>
      <div id={id} className="if-fold-bd">
        {children}
      </div>
    </details>
  );
}
