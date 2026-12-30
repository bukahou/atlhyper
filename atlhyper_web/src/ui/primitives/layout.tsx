/**
 * 版面部件：卡片、页头、数字块、键值、空状态、AtlHyper 的一句话、页签、表单项。
 */
"use client";

import type { ReactNode } from "react";
import { useSelectedInView } from "@/ui/hooks/useSelectedInView";
import { BlockBoundary } from "@/ui/states/BlockBoundary";
import { Icon, type IconName } from "./icons";
import { Dot, type Tone } from "./basic";

export function Card({ id, title, aside, children, className, pad }: { id?: string; title?: ReactNode; aside?: ReactNode; children: ReactNode; className?: string; pad?: boolean }) {
  return (
    <section id={id} className={`card${pad ? " pad" : ""}${className ? ` ${className}` : ""}`}>
      {title !== undefined && (
        <header className="card-hd">
          <h2>{title}</h2>
          {aside}
        </header>
      )}
      <BlockBoundary>{children}</BlockBoundary>
    </section>
  );
}

export const CardBody = ({ children, className }: { children: ReactNode; className?: string }) => (
  <div className={`card-bd${className ? ` ${className}` : ""}`}>{children}</div>
);

export function PageHeader({ id, title, desc, actions, className }: { id?: string; title: ReactNode; desc?: ReactNode; actions?: ReactNode; className?: string }) {
  return (
    <div id={id} className={`ph${className ? ` ${className}` : ""}`}>
      <div>
        <h1>{title}</h1>
        {desc && <p>{desc}</p>}
      </div>
      {actions && <div className="row wrap">{actions}</div>}
    </div>
  );
}

export function Stat({ label, value, unit, note, tone, className = "c3" }: { label: ReactNode; value: ReactNode; unit?: ReactNode; note?: ReactNode; tone?: Tone; className?: string }) {
  return (
    <section className={`card stat ${className}`}>
      <span>
        {label}
        {tone && <Dot tone={tone} />}
      </span>
      <strong>
        {value}
        {unit && <small>{unit}</small>}
      </strong>
      <p>{note ?? " "}</p>
    </section>
  );
}

export function Kv({ rows }: { rows: [ReactNode, ReactNode][] }) {
  return (
    <dl className="kv">
      {rows.map(([k, v], i) => (
        <div key={i} style={{ display: "contents" }}>
          <dt>{k}</dt>
          <dd>{v}</dd>
        </div>
      ))}
    </dl>
  );
}

export const Empty = ({ children }: { children: ReactNode }) => <div className="empty">{children}</div>;

/** AtlHyper 的一句话（每页顶上那句结论也用它） */
export function AiLine({ children, action, className }: { children: ReactNode; action?: ReactNode; className?: string }) {
  return (
    <div className={`ai-line${className ? ` ${className}` : ""}`}>
      <Icon name="spark" />
      <p>{children}</p>
      {action}
    </div>
  );
}

/** 页签；窄屏放不下时横向滚动，选中的那个始终滚到看得见的地方 */
export function Tabs<T extends string>({ tabs, value, onChange, className }: { tabs: { value: T; label: ReactNode; count?: number }[]; value: T; onChange: (v: T) => void; className?: string }) {
  const strip = useSelectedInView<HTMLElement>(`${value}/${tabs.map((x) => x.count ?? "").join(",")}`); // 条数后到，页签变宽了再滚一次
  return (
    <nav ref={strip} className={`tabs${className ? ` ${className}` : ""}`} role="tablist">
      {tabs.map((t) => (
        <button
          key={t.value}
          type="button"
          role="tab"
          aria-selected={t.value === value}
          className={t.value === value ? "on" : undefined}
          onClick={() => onChange(t.value)}
        >
          {t.label}
          {t.count !== undefined && <b>{t.count}</b>}
        </button>
      ))}
    </nav>
  );
}

/** 弹窗与说明里的提示：普通（锁）、告诉一件事（淡蓝底）、要注意（三角）、出错 */
export function Note({ tone = "", icon, children }: { tone?: "" | "acc" | "warn" | "crit"; icon?: IconName; children: ReactNode }) {
  return (
    <p className={`mnote ${tone}`}>
      <Icon name={icon ?? (tone === "acc" ? "info" : tone ? "alert" : "lock")} />
      <span>{children}</span>
    </p>
  );
}

export function Field({ label, hint, children }: { label: ReactNode; hint?: ReactNode; children: ReactNode }) {
  return (
    <label className="field">
      <span>{label}</span>
      {children}
      {hint && <small>{hint}</small>}
    </label>
  );
}
