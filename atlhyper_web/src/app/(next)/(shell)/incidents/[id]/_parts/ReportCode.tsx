"use client";

/**
 * 调查报告里的代码三栏：
 * - 代码位置：「路径:起–止 @短提交」链到那几行、角色、说明与依据；有 code.read 时可以点开看那几行（只读这个服务的代码来源）
 * - 新引入还是旧问题：交报告时后端存下的判断与三个时刻；有 code.read 与 traces.read 时再取现在的判断，结论不同时标「报告之后又有变化」
 * - 代码修改建议：标题、理由、位置链接、建议的写法（标明建议、未编译未测试，带复制）
 * 以前的报告没有这三栏：一栏也不画。
 */
import { useState } from "react";
import { useQuery } from "@tanstack/react-query";
import { toast } from "sonner";
import type { IncidentInvestigation } from "@/api/aiops";
import type { CodeTarget } from "@/api/code";
import { useCan } from "@/hooks/useCan";
import { useCurrentCluster } from "@/hooks/useCurrentCluster";
import { useI18n } from "@/i18n/context";
import { errorCodeQuery } from "@/queries/code";
import { CodeSnippet } from "@/ui/code/CodeSnippet";
import { OriginMoments } from "@/ui/code/OriginMoments";
import { fill } from "@/ui/format/template";
import { shortDateTime } from "@/ui/format/time";
import { useNow } from "@/ui/hooks/useNow";
import { Btn, Tag } from "@/ui/primitives/basic";
import { Locked } from "@/ui/states/Locked";

type Findings = IncidentInvestigation["findings"];
type Origin = NonNullable<Findings["codeOrigin"]>;
type Location = NonNullable<Findings["codeLocations"]>[number];
type Fix = NonNullable<Findings["codeFixes"]>[number];

/** 代码位置的写法：路径:起–止 @短提交 */
function useAt() {
  const { t } = useI18n();
  const x = t.ui.codeLocate.report;
  return (p: { path: string; startLine: number; endLine: number; revision?: string }) =>
    fill(p.endLine > p.startLine ? x.at : x.atLine, { path: p.path, from: p.startLine, to: p.endLine, short: (p.revision ?? "").slice(0, 7) });
}

/** 按服务读那几行要的对象：位置在后端定位用的那个服务的仓库里时才有（片段只读这个服务的代码来源） */
function targetOf(origin: Origin | undefined, repo: string, revision?: string): CodeTarget | null {
  if (!origin || !origin.source.repo || origin.source.repo.toLowerCase() !== repo.toLowerCase()) return null;
  return { namespace: origin.namespace, service: origin.service, env: origin.environment, revision };
}

export function ReportCode({ f }: { f: Findings }) {
  const locations = f.codeLocations ?? [];
  const fixes = f.codeFixes ?? [];
  return (
    <>
      {locations.length > 0 && <Locations items={locations} origin={f.codeOrigin} />}
      {f.codeOrigin && <ReportOrigin o={f.codeOrigin} />}
      {fixes.length > 0 && <Fixes items={fixes} />}
    </>
  );
}

function Locations({ items, origin }: { items: Location[]; origin?: Origin }) {
  const { t } = useI18n();
  const x = t.ui.codeLocate.report;
  const at = useAt();
  return (
    <section className="inv-next">
      <h3>{x.locations}</h3>
      <ul>
        {items.map((l, i) => (
          <li key={i}>
            <span className="row wrap">
              <a className="mono" href={l.url} target="_blank" rel="noreferrer">{at(l)}</a>
              <Tag line>{x.role[l.role]}</Tag>
            </span>
            <b>{l.statement}</b>
            <small>{l.basis}</small>
            <Lines target={targetOf(origin, l.repo, l.revision)} path={l.path} line={l.startLine} />
          </li>
        ))}
      </ul>
    </section>
  );
}

/** 点开再读那几行（code.read；没有时锁着；不是这个服务仓库里的位置只给链接） */
function Lines({ target, path, line }: { target: CodeTarget | null; path: string; line: number }) {
  const { t } = useI18n();
  const x = t.ui.codeLocate.report;
  const can = useCan();
  const { clusterId } = useCurrentCluster();
  const [open, setOpen] = useState(false);
  if (!target || clusterId === "") return null;
  if (!can("code.read")) return <Locked need="code.read" />;
  return (
    <>
      <span>
        <Btn small onClick={() => setOpen(!open)}>{open ? x.hideLines : x.showLines}</Btn>
      </span>
      {open && <CodeSnippet clusterId={clusterId} target={target} path={path} line={line} />}
    </>
  );
}

function ReportOrigin({ o }: { o: Origin }) {
  const { t } = useI18n();
  const x = t.ui.codeLocate.report;
  const now = useNow(60_000);
  const can = useCan();
  const { clusterId } = useCurrentCluster();
  const canNow = can("code.read") && can("traces.read");
  const current = useQuery(errorCodeQuery(clusterId, o.fingerprint, { since: "24h" }, canNow));
  const changedTo = current.data && current.data.origin.verdict !== o.origin.verdict ? current.data.origin.verdict : null;
  return (
    <section className="inv-next">
      <h3>{x.origin}</h3>
      <p className="xs mut2">
        {x.originAside} · {fill(x.locatedAt, { service: [o.namespace, o.service].filter(Boolean).join("/"), at: shortDateTime(o.locatedAt, now) })}
      </p>
      {changedTo && (
        <p className="sm warn" role="status">
          {fill(x.changed, { verdict: t.ui.codeLocate.origin.verdict[changedTo] })}
        </p>
      )}
      <OriginMoments o={o.origin} />
    </section>
  );
}

function Fixes({ items }: { items: Fix[] }) {
  const { t } = useI18n();
  const x = t.ui.codeLocate.report;
  const at = useAt();
  const copy = (text: string) =>
    navigator.clipboard.writeText(text).then(
      () => toast.success(x.copied),
      () => toast.error(x.copyFailed),
    );
  return (
    <section className="inv-next">
      <h3>{x.fixes}</h3>
      <ol>
        {items.map((f) => (
          <li key={f.key}>
            <b>{f.title}</b>
            <small>{f.rationale}</small>
            <a className="mono xs" href={f.url} target="_blank" rel="noreferrer">{at(f)}</a>
            {f.suggestion && (
              <>
                <span className="row wrap xs mut2">
                  {x.suggestion}
                  <Btn small onClick={() => copy(f.suggestion ?? "")}>{x.copy}</Btn>
                </span>
                <pre className="inv-suggest">{f.suggestion}</pre>
              </>
            )}
          </li>
        ))}
      </ol>
    </section>
  );
}
