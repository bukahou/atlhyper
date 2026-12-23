"use client";

/**
 * 一页的筛选：每组前面写它管什么，组与组之间有分隔。选项少的（状态、环境、来源、耗时）用并排的按钮，
 * 名单（命名空间、服务、种类）用下拉框 —— 同一件事在每一页都是同一种控件。
 * 窄屏收成一行：「筛选」按钮与已选的几项，点开才列出各组；顶栏的时间范围窄屏放不下，这一页用得上时是第一组。
 */
import { useState, type ReactNode } from "react";
import { useI18n } from "@/i18n/context";
import { fill } from "@/ui/format/template";
import { RangeChip, RangeGroup } from "@/ui/shell/RangeFilter";
import { useFilterBarPresent, useIsRangeInUse } from "@/ui/shell/range-use";
import { Btn, Chip } from "./basic";

export interface FilterOption {
  value: string;
  label: string;
  count?: number | string;
  disabled?: boolean;
  title?: string;
}

export interface FilterGroup {
  key: string;
  label: string;
  value: string;
  /** 第一项是「不筛」 */
  options: FilterOption[];
  onChange: (value: string) => void;
  as?: "select";
}

/** 后端给的一项名字与个数 */
interface Facet {
  name: string;
  count: number;
}

/** 「不筛环境」的选项值（环境名为空串 = 未标环境，是真的一项） */
const ANY_ENV = "*";

/** 环境那一组（服务、错误、链路共用）：只有一个环境时不出 */
export function useEnvFilter(facets: Facet[], env: string | null, onChange: (env: string | null) => void): FilterGroup | null {
  const { t } = useI18n();
  const s = t.ui.services.env;
  if (facets.length <= 1) return null;
  return {
    key: "env",
    label: s.switchLabel,
    value: env ?? ANY_ENV,
    options: [{ value: ANY_ENV, label: s.any }, ...facets.map((f) => ({ value: f.name, label: f.name || s.unlabeled, count: f.count }))],
    onChange: (v) => onChange(v === ANY_ENV ? null : v),
  };
}

interface FilterBarProps {
  groups: (FilterGroup | null | false)[];
  /** 搜索框等，放在最前 */
  children?: ReactNode;
  className?: string;
  /** 外壳替没有筛选的页出的那一行（只有时间范围） */
  ofShell?: boolean;
}

export function FilterBar({ groups, children, className = "c12", ofShell = false }: FilterBarProps) {
  const { t } = useI18n();
  const s = t.ui.states;
  const [open, setOpen] = useState(false);
  // 这一页有块跟着顶栏的时间走：窄屏顶栏放不下，时间是筛选里的第一组
  const withRange = useIsRangeInUse();
  useFilterBarPresent(!ofShell);
  const shown = groups.filter((g): g is FilterGroup => !!g);
  const active = shown.flatMap((g) => {
    const at = g.options.findIndex((o) => o.value === g.value);
    return at > 0 ? [{ group: g, option: g.options[at] }] : [];
  });
  return (
    <div className={`fbar ${className}${open ? " open" : ""}`}>
      {children}
      <div className="fbar-top">
        <Btn small icon="set" onClick={() => setOpen((v) => !v)} expanded={open}>
          {s.filter}
        </Btn>
        {withRange && <RangeChip onClick={() => setOpen((v) => !v)} />}
        {active.map(({ group, option }) => (
          <Chip key={group.key} on onClick={() => group.onChange(group.options[0].value)}>
            {fill(s.filterChip, { label: group.label, value: option.label })} ✕
          </Chip>
        ))}
      </div>
      <div className="fbar-groups">
        {withRange && <RangeGroup />}
        {shown.map((g) => (
          <Group key={g.key} g={g} />
        ))}
      </div>
    </div>
  );
}

function Group({ g }: { g: FilterGroup }) {
  if (g.as === "select") {
    return (
      <label className="fgroup">
        <span>{g.label}</span>
        <select className="input sel" value={g.value} onChange={(e) => g.onChange(e.target.value)}>
          {g.options.map((o) => (
            <option key={o.value} value={o.value} disabled={o.disabled}>
              {o.count === undefined ? o.label : `${o.label} · ${o.count}`}
            </option>
          ))}
        </select>
      </label>
    );
  }
  return (
    <div className="fgroup" role="group" aria-label={g.label}>
      <span>{g.label}</span>
      {g.options.map((o, i) => {
        const on = o.value === g.value;
        return (
          // 再点一下选中的那一项 = 不筛
          <Chip key={o.value} on={on} disabled={o.disabled} title={o.title} onClick={() => g.onChange(on && i > 0 ? g.options[0].value : o.value)}>
            {o.label}
            {o.count !== undefined && <b>{o.count}</b>}
          </Chip>
        );
      })}
    </div>
  );
}
