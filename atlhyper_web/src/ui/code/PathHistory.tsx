"use client";

/**
 * 一个文件或目录的修改历史：从线上的提交往回，改了它的提交，每条写随哪次发布上线（后端按版本历史算）。要 code.read。
 */
import { useQuery } from "@tanstack/react-query";
import type { CodeTarget } from "@/api/code";
import { useI18n } from "@/i18n/context";
import { codeHistoryQuery } from "@/queries/code";
import { fill } from "@/lib/format/template";
import { shortDateTime } from "@/lib/format/time";
import { useNow } from "@/ui/hooks/useNow";
import { LoadFailed } from "@/ui/states/LoadFailed";

const LIMIT = 20;

export function PathHistory({ clusterId, target, path }: { clusterId: string; target: CodeTarget; path: string }) {
  const { t } = useI18n();
  const x = t.ui.codeLocate.history;
  const now = useNow(60_000);
  const q = useQuery(codeHistoryQuery(clusterId, target, path, LIMIT));
  if (q.isPending) return <div className="code-how">{x.loading}</div>;
  if (q.isError || !q.data) return <div className="code-how"><LoadFailed query={q} line what={x.failed} /></div>;
  if (q.data.items.length === 0) return <div className="code-how">{x.empty}</div>;
  return (
    <ul className="code-commits code-how">
      {q.data.items.map((c) => (
        <li key={c.sha}>
          <a className="mono" href={c.url} target="_blank" rel="noreferrer">{c.short}</a>
          <span className="code-title">{c.title}</span>
          <span className="xs mut2">
            {c.author} · {shortDateTime(c.at, now)} · {fill(x.live[c.liveBasis], { at: c.liveAt ? shortDateTime(c.liveAt, now) : "", rev: c.liveRevision })}
          </span>
        </li>
      ))}
    </ul>
  );
}
