"use client";

/**
 * 编辑仓库对应的服务：一行一个「命名空间/名称」，这个服务有两个以上环境时（选项由后端给）这一行可以只对一个环境；
 * 不选 = 各环境都算。已登记的带了环境、而这个环境已不在选项里时仍列出它（不悄悄丢掉）。
 */
import { useState } from "react";
import type { ServiceTargetOption } from "@/api/github";
import { useI18n } from "@/i18n/context";
import { hasRow, isServiceRefText, type RepoServiceRow } from "@/lib/repo-services-input";
import { fill } from "@/ui/format/template";

/** 选「各环境都算」时 select 的值（环境名不会是它；空串留给「未标环境」） */
const ANY_ENV = "\u0000any";

export function RepoServiceRows({ rows, onChange, options }: { rows: RepoServiceRow[]; onChange: (rows: RepoServiceRow[]) => void; options: ServiceTargetOption[] }) {
  const { t } = useI18n();
  const g = t.ui.github;
  const se = t.ui.services.env;
  const [text, setText] = useState("");
  const [problem, setProblem] = useState("");
  const envsOf = (row: RepoServiceRow): string[] => {
    const listed = options.find((o) => `${o.namespace}/${o.name}` === row.text)?.environments ?? [];
    return row.env !== null && !listed.includes(row.env) ? [...listed, row.env] : listed;
  };
  const add = () => {
    const v = text.trim();
    if (!v) return;
    if (!isServiceRefText(v)) return setProblem(g.invalid);
    if (hasRow(rows, { text: v, env: null })) return setProblem(g.duplicate);
    onChange([...rows, { text: v, env: null }]);
    setText("");
    setProblem("");
  };
  const setEnv = (i: number, env: string | null) => {
    const next = { ...rows[i], env };
    if (hasRow(rows.filter((_, j) => j !== i), next)) return setProblem(g.duplicate);
    setProblem("");
    onChange(rows.map((r, j) => (j === i ? next : r)));
  };
  return (
    <div className="field">
      {rows.map((row, i) => {
        const envs = envsOf(row);
        return (
          <div key={`${row.text}|${row.env ?? ANY_ENV}`} className="row wrap">
            <span className="mono">{row.text}</span>
            {envs.length > 0 && (
              <select className="input sel" value={row.env ?? ANY_ENV} onChange={(e) => setEnv(i, e.target.value === ANY_ENV ? null : e.target.value)} aria-label={fill(g.envAria, { label: g.envLabel, service: row.text })} title={g.envHint}>
                <option value={ANY_ENV}>{g.envAny}</option>
                {envs.map((env) => (
                  <option key={env} value={env}>
                    {env || se.unlabeled}
                  </option>
                ))}
              </select>
            )}
            <button type="button" className="chip on" onClick={() => onChange(rows.filter((_, j) => j !== i))} aria-label={fill(g.remove, { ref: row.text })}>
              ✕
            </button>
          </div>
        );
      })}
      <input
        className="input"
        value={text}
        list="repo-service-options"
        placeholder={g.editPlaceholder}
        aria-label={g.colServices}
        onChange={(e) => {
          setText(e.target.value);
          setProblem("");
        }}
        onKeyDown={(e) => {
          if (e.key === "Enter" || e.key === ",") {
            e.preventDefault();
            add();
          }
        }}
        onBlur={add}
      />
      <datalist id="repo-service-options">
        {options.map((o) => (
          <option key={`${o.namespace}/${o.name}`} value={`${o.namespace}/${o.name}`} />
        ))}
      </datalist>
      {problem && <small className="field-error">{problem}</small>}
    </div>
  );
}
