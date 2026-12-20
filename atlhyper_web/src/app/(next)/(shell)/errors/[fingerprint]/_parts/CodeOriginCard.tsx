"use client";

/**
 * 「新引入还是旧问题」：结论、看的那几行、三个时刻（这几行最后的改动、它随哪次发布上线、这种错误第一次出现）与上线到第一次出现隔了多久，
 * 第一次出现之前的发布带进来的改动；可展开看那个提交改了什么、这个文件的修改历史。判断在后端一处（按码出文字），这里只展示。
 */
import { useState } from "react";
import type { UseQueryResult } from "@tanstack/react-query";
import type { CodeOrigin, CodeTarget, ErrorCodeView } from "@/api/code";
import { useI18n } from "@/i18n/context";
import { CommitFiles } from "@/ui/code/CommitFiles";
import { PathHistory } from "@/ui/code/PathHistory";
import { OriginMoments } from "@/ui/code/OriginMoments";
import { Btn } from "@/ui/primitives/basic";
import { Card } from "@/ui/primitives/layout";
import { Locked } from "@/ui/states/Locked";

type Props = { query: UseQueryResult<ErrorCodeView>; canRead: boolean; contentLocked: boolean; clusterId: string; target: CodeTarget };

export function CodeOriginCard({ query, canRead, contentLocked, clusterId, target }: Props) {
  const { t } = useI18n();
  const x = t.ui.codeLocate.origin;
  const head = { title: x.title, aside: <span>{x.aside}</span> };
  if (!canRead || contentLocked) {
    return (
      <Card {...head}>
        <div className="card-bd">
          <Locked need={canRead ? "traces.read" : "code.read"} />
        </div>
      </Card>
    );
  }
  if (query.isPending || query.isError || !query.data) {
    return (
      <Card {...head}>
        <div className="code-how">{query.isPending ? t.ui.codeLocate.loading : t.ui.codeLocate.failed}</div>
      </Card>
    );
  }
  const v = query.data;
  return (
    <Card {...head}>
      <OriginBody o={v.origin} clusterId={clusterId} target={{ ...target, revision: v.source.revision || undefined }} />
    </Card>
  );
}

function OriginBody({ o, clusterId, target }: { o: CodeOrigin; clusterId: string; target: CodeTarget }) {
  const { t } = useI18n();
  const x = t.ui.codeLocate.origin;
  const [open, setOpen] = useState<"" | "commit" | "history">("");
  const path = o.lines[0]?.path ?? "";
  return (
    <>
      <OriginMoments o={o} />
      <div className="code-snip-ft">
        {o.lastChange && <Btn small onClick={() => setOpen(open === "commit" ? "" : "commit")}>{open === "commit" ? x.hide : x.showCommit}</Btn>}
        {path && <Btn small onClick={() => setOpen(open === "history" ? "" : "history")}>{open === "history" ? x.hide : x.showHistory}</Btn>}
      </div>
      {open === "commit" && o.lastChange && <CommitFiles clusterId={clusterId} target={target} sha={o.lastChange.sha} />}
      {open === "history" && path && <PathHistory clusterId={clusterId} target={target} path={path} />}
      <div className="code-snip-ft">{x.limits}</div>
    </>
  );
}
