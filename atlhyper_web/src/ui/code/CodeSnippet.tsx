"use client";

/**
 * 代码片段：线上那个提交下一个文件的几行，出错的那一行高亮。读要 code.read（私有仓库后端记审计）；
 * 凭据类文件后端不给内容，疑似凭据的值后端已替换，这里只展示。
 */
import { useQuery } from "@tanstack/react-query";
import type { CodeTarget } from "@/api/code";
import { useI18n } from "@/i18n/context";
import { codeSnippetQuery } from "@/queries/code";
import { LoadFailed } from "@/ui/states/LoadFailed";

/** 片段默认前后几行 */
const AROUND = 8;

export function CodeSnippet({ clusterId, target, path, line }: { clusterId: string; target: CodeTarget; path: string; line: number }) {
  const { t } = useI18n();
  const x = t.ui.codeLocate;
  const q = useQuery(codeSnippetQuery(clusterId, target, path, line, AROUND));
  if (q.isPending) return <div className="code-snip-ft">{x.snippet.loading}</div>;
  if (q.isError || !q.data) return <div className="code-snip-ft"><LoadFailed query={q} line what={x.snippet.failed} /></div>;
  const s = q.data;
  if (s.withheld) return <div className="code-snip-ft">{x.snippet.withheld}</div>;
  return (
    <>
      <div className="code-snip" role="region" aria-label={path}>
        {s.lines.map((text, i) => {
          const n = s.startLine + i;
          return (
            <div key={n} className={n === s.highlight ? "hl" : undefined}>
              <b>{n}</b>
              <span>{text}</span>
            </div>
          );
        })}
      </div>
      <div className="code-snip-ft">
        <a href={s.url} target="_blank" rel="noreferrer">{x.openFile}</a>
        {s.redacted && <span>{x.snippet.redacted}</span>}
      </div>
    </>
  );
}
