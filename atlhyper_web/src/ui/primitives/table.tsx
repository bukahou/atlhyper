/**
 * 表格：一行是一个 grid，列宽由列定义给出（与设计稿的 table() 相同的结构）。
 * 行可以是链接、按钮（打开抽屉 / 展开）或普通行。
 */
"use client";

import type { ReactNode } from "react";
import { UiLink } from "./basic";

export interface Column {
  key: string;
  header: ReactNode;
  label?: string; // 手机上写在值前面的列名；表头不是文字（能点着排序）时给
  width: string; // CSS grid 列宽，如 "minmax(120px,1fr)"、"64px"
  align?: "right";
  wrap?: boolean; // 允许换行（长文字）
}

export interface Row {
  key: string;
  cells: Record<string, ReactNode>;
  href?: string;
  onClick?: () => void;
  open?: boolean;
  after?: ReactNode; // 展开在这一行下面的内容
  note?: ReactNode; // 各列下面另起一行的一句话，从第二列写起
  dim?: boolean; // 停用着的：字暗一点
  selected?: boolean; // 点一行在旁边看它的表：现在看的是不是这一行（不给 = 这张表不选行）
}

/**
 * dense：列多、放在半宽卡片里时收紧列距，免得最后几列被挤到要横着滚才看得到。
 * 手机上不出表头、不横着滚，一行分几行写，每个值前面写上列名（第一列就是这一行是谁，不写），见 stack.css。
 * ownPhone：这张表在手机上另有样子（留着表头、只留要比的两三列），样式写在它自己的类下面，同样不能横着滚
 */
export function Table({ columns, rows, label, dense, ownPhone = false }: { columns: Column[]; rows: Row[]; label?: string; dense?: boolean; ownPhone?: boolean }) {
  const template = columns.map((c) => c.width).join(" ");
  const cell = (c: Column, content: ReactNode, named = false) => (
    <span key={c.key} className={[c.align === "right" && "r", c.wrap && "wrapc", named && (content === null || content === undefined || content === "") && "none"].filter(Boolean).join(" ")}>
      {named && c.header && <i className="kl">{c.label ?? c.header}</i>}
      {named && typeof content === "string" ? <span>{content}</span> : content}
    </span>
  );
  return (
    <div className="tblwrap">
      <div className={`tbl${dense ? " dense" : ""}${ownPhone ? "" : " stack"}`} style={{ ["--cols" as string]: template }} role="table" aria-label={label}>
        <div className="tr th" role="row">
          {columns.map((c) => cell(c, c.header))}
        </div>
        {rows.map((r) => {
          const cells = [...columns.map((c, i) => cell(c, r.cells[c.key], !ownPhone && i > 0)), r.note ? <span key="note" className="tr-note">{r.note}</span> : null];
          const cls = `tr${r.open || r.selected ? " open" : ""}${r.dim ? " dim" : ""}`;
          let line: ReactNode;
          if (r.href) line = <UiLink href={r.href} className={cls}>{cells}</UiLink>;
          else if (r.onClick) line = <button type="button" className={`${cls} tr-btn`} onClick={r.onClick} aria-expanded={r.after !== undefined ? !!r.open : undefined} aria-pressed={r.selected}>{cells}</button>;
          else line = <div className={cls} role="row">{cells}</div>;
          return (
            <div key={r.key} style={{ display: "contents" }}>
              {line}
              {r.open && r.after}
            </div>
          );
        })}
      </div>
    </div>
  );
}
