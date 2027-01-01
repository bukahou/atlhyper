/**
 * 最小的部件：状态点、标签、按钮、量条、开关、分段选择。样式在 ui/styles/app.css（与设计稿同名的类）。
 */
"use client";

import Link from "next/link";
import type { ReactNode } from "react";
import { isInternalPath } from "@/lib/paths";
import { Icon, type IconName } from "./icons";

export type Tone = "" | "ok" | "warn" | "crit" | "acc";

export const Dot = ({ tone = "" }: { tone?: Tone }) => <i className={`dot ${tone}`} />;

export function Pill({ tone = "", pulse, children }: { tone?: Tone; pulse?: boolean; children: ReactNode }) {
  return (
    <span className={`pill ${tone}`}>
      <i className={pulse ? "pulse" : "dot"} />
      {children}
    </span>
  );
}

export function Tag({ tone = "", line, strong, title, children }: { tone?: Tone; line?: boolean; strong?: boolean; title?: string; children: ReactNode }) {
  return <span title={title} className={`tag${tone ? ` ${tone}` : ""}${line ? " line" : ""}${strong ? " strong" : ""}`}>{children}</span>;
}

/**
 * 链接：站内地址用 Next 的 Link（客户端路由）；外部网址用普通 <a>。prefetch=false：不点就不请求（地址是模型写的时用）
 */
export function UiLink({ href, className, children, title, onClick, prefetch }: { href: string; className?: string; children: ReactNode; title?: string; onClick?: () => void; prefetch?: false }) {
  if (isInternalPath(href)) {
    return <Link href={href} className={className} title={title} onClick={onClick} prefetch={prefetch}>{children}</Link>;
  }
  return <a href={href} className={className} title={title} onClick={onClick}>{children}</a>;
}

type BtnVariant = "" | "primary" | "ghost" | "danger";

interface BtnProps {
  children: ReactNode;
  variant?: BtnVariant;
  small?: boolean;
  icon?: IconName;
  href?: string;
  onClick?: () => void;
  disabled?: boolean;
  type?: "button" | "submit";
  title?: string;
  /** 点了展开一块内容的按钮：现在是不是展开的 */
  expanded?: boolean;
}

export function Btn({ children, variant = "", small, icon, href, onClick, disabled, type = "button", title, expanded }: BtnProps) {
  const cls = `btn${variant ? ` ${variant}` : ""}${small ? " sm" : ""}`;
  const inner = (
    <>
      {icon && <Icon name={icon} />}
      {children}
    </>
  );
  if (href) return <UiLink href={href} className={cls} title={title} onClick={onClick}>{inner}</UiLink>;
  return (
    <button type={type} className={cls} onClick={onClick} disabled={disabled} title={title} aria-expanded={expanded}>
      {inner}
    </button>
  );
}

/** 没权限的按钮：灰、带锁，点不了；title 写要什么等级 */
export function LockedBtn({ children, title }: { children: ReactNode; title: string }) {
  return (
    <span className="btn sm locked" title={title} aria-disabled="true">
      <Icon name="lock" />
      {children}
    </span>
  );
}

export function Chip({ on, children, onClick, disabled, title, className }: { on?: boolean; children: ReactNode; onClick?: () => void; disabled?: boolean; title?: string; className?: string }) {
  if (onClick) {
    return (
      <button type="button" className={`chip${on ? " on" : ""}${className ? ` ${className}` : ""}`} onClick={onClick} aria-pressed={on} disabled={disabled} title={title}>
        {children}
      </button>
    );
  }
  return <span className={`chip${on ? " on" : ""}`}>{children}</span>;
}

export const Kbd = ({ children }: { children: ReactNode }) => <kbd>{children}</kbd>;

export function Meter({ value, tone = "" }: { value: number; tone?: Tone }) {
  return (
    <span className={`meter ${tone}`}>
      <u style={{ width: `${Math.max(0, Math.min(100, value))}%` }} />
    </span>
  );
}

/** 量条加右侧数字（表格里的「用量」列） */
export function MeterValue({ value, tone = "", children }: { value: number; tone?: Tone; children: ReactNode }) {
  return (
    <span className="sp">
      <Meter value={value} tone={tone} />
      <em className={tone === "crit" || tone === "warn" ? "hot" : ""}>{children}</em>
    </span>
  );
}

/** 单独摆着的开关：右边写字说明开了是什么，点字也能切换。放在表格列里、旁边已有字的用 Switch */
export function SwitchField(props: { on: boolean; onChange: (next: boolean) => void; label: string; disabled?: boolean }) {
  return (
    <label className="switch-field">
      <Switch {...props} />
      <span>{props.label}</span>
    </label>
  );
}

/** 开关：给了 onChange 就能点；没给就只是显示。旁边要看得出它管什么（列名、那一行的字），没有时用 SwitchField */
export function Switch({ on, onChange, label, disabled }: { on: boolean; onChange?: (next: boolean) => void; label: string; disabled?: boolean }) {
  if (!onChange) return <i className={`switch${on ? " on" : ""}`} role="img" aria-label={label} />;
  return (
    <button
      type="button"
      role="switch"
      aria-checked={on}
      aria-label={label}
      disabled={disabled}
      className={`switch${on ? " on" : ""}`}
      onClick={() => onChange(!on)}
    />
  );
}

/** 分段选择（时间范围、弹窗里的几选一） */
export function Seg<T extends string>({ options, value, onChange, label, disabled }: { options: { value: T; label: ReactNode }[]; value: T; onChange: (v: T) => void; label: string; disabled?: boolean }) {
  return (
    <span className="seg" role="group" aria-label={label}>
      {options.map((o) => (
        <button key={o.value} type="button" aria-pressed={o.value === value} disabled={disabled} onClick={() => onChange(o.value)}>
          {o.label}
        </button>
      ))}
    </span>
  );
}

export const Spinner = () => <i className="spin" aria-hidden="true" />;

export const Skeleton = ({ width }: { width?: string }) => <span className="skel" style={width ? { width } : undefined} />;
