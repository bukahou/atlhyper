"use client";

/**
 * 「出错的位置」的第二层：靠什么定位的、能定位到什么程度、为什么退到下一步、样例跑的提交怎么认出来的（都按后端给的码出文字），
 * 主位置的片段与候选。没有 code.read 时整层锁着。
 */
import type { UseQueryResult } from "@tanstack/react-query";
import type { CodeTarget, ErrorCodeView } from "@/api/code";
import { useI18n } from "@/i18n/context";
import { CodeSnippet } from "@/ui/code/CodeSnippet";
import { fill } from "@/ui/format/template";
import { Tag } from "@/ui/primitives/basic";
import { Locked } from "@/ui/states/Locked";

export function StackCodeLayer({ query, canRead, clusterId, target }: { query: UseQueryResult<ErrorCodeView>; canRead: boolean; clusterId: string; target: CodeTarget }) {
  const { t } = useI18n();
  const x = t.ui.codeLocate;
  if (!canRead) {
    return (
      <div className="card-bd">
        <Locked need="code.read" />
      </div>
    );
  }
  if (query.isPending) return <div className="code-how">{x.loading}</div>;
  if (query.isError || !query.data) return <div className="code-how">{x.failed}</div>;
  const v = query.data;
  const at = { ...target, revision: v.source.revision || undefined };
  return (
    <>
      <div className="code-how">
        <span>
          {x.method[v.method]}
          {x.precision[v.precision] && <> · <Tag line>{x.precision[v.precision]}</Tag></>}
          {v.source.repo && v.source.short && <span className="mono xs mut2"> · {fill(x.source, { repo: v.source.repo, short: v.source.short })}</span>}
          {x.sampleRevision[v.source.sampleRevision] && <span className="xs mut2"> · {x.sampleRevision[v.source.sampleRevision]}</span>}
        </span>
        {v.reasons.map((r) => (
          <span key={r} className="xs mut2">{x.reasons[r]}</span>
        ))}
        {v.primary && (
          <span className="mono">
            {x.primary}：<a href={v.primary.url} target="_blank" rel="noreferrer">{v.primary.repoPath}{v.primary.line > 0 ? `:${v.primary.line}` : ""}</a>
          </span>
        )}
      </div>
      {v.primary && v.primary.line > 0 && <CodeSnippet clusterId={clusterId} target={at} path={v.primary.repoPath} line={v.primary.line} />}
      {v.candidates.length > 0 && (
        <div className="code-how">
          <span>{x.candidates}</span>
          {v.candidates.map((c) => (
            <a key={c.repoPath} className="mono" href={c.url} target="_blank" rel="noreferrer">
              {c.repoPath}{c.line > 0 ? `:${c.line}` : ""}
            </a>
          ))}
        </div>
      )}
    </>
  );
}
