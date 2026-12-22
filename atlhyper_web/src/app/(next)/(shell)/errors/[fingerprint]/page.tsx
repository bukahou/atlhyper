"use client";

/**
 * 一种错误（/errors/{fingerprint}）：主卡先说结论（新引入还是旧问题、出错在哪一行、报的什么错），侧卡是现在怎么样；
 * 下面是从哪调过来的与出错的请求；怎么判断的默认收起。
 * 次数、趋势、出在哪访客也能看；代码要 code.read，调用栈与样例要 traces.read，日志要 logs.read（后端按权限给）。
 */
import { useParams } from "next/navigation";
import { useQuery } from "@tanstack/react-query";
import { isAxiosError } from "axios";
import type { ErrorGroupDetail } from "@/api/errors";
import { useI18n } from "@/i18n/context";
import { useCan } from "@/hooks/useCan";
import { useCurrentCluster } from "@/hooks/useCurrentCluster";
import type { TimeRangeParams } from "@/lib/time-range";
import { errorCodeQuery } from "@/queries/code";
import { errorDetailQuery } from "@/queries/errors";
import { errorTitle } from "@/ui/errors/format";
import { usePageRange } from "@/ui/hooks/usePageRange";
import { uiRangeParams } from "@/ui/hooks/useUiRange";
import { paths, type PathRange } from "@/ui/paths";
import { Empty } from "@/ui/primitives/layout";
import { useCrumbs } from "@/ui/shell/crumbs";
import { FixedRangeBar } from "@/ui/shell/FixedRangeBar";
import { QueryBlock } from "@/ui/states/QueryBlock";
import { CallPathCard } from "./_parts/CallPathCard";
import { ErrorHead } from "./_parts/ErrorHead";
import { HowCard } from "./_parts/HowCard";
import { MainCard } from "./_parts/MainCard";
import { NowCard } from "./_parts/NowCard";
import { RequestsCard } from "./_parts/RequestsCard";

export default function ErrorDetailPage() {
  const { t } = useI18n();
  const s = t.ui.errors;
  const fingerprint = decodeURIComponent(useParams<{ fingerprint: string }>().fingerprint ?? "");
  const { clusterId } = useCurrentCluster();
  const { range, fixed } = usePageRange(t.ui.time.fixedRangeLock);
  // 地址里带了一段时间时，这一页跳到别的错误、错误列表、链路、日志都带着它
  const keepRange: PathRange = fixed ? { from: fixed.from, to: fixed.to } : {};
  const query = useQuery(errorDetailQuery(clusterId, fingerprint, uiRangeParams(range)));
  const d = query.data;
  useCrumbs([{ label: s.crumb, href: paths.errors(undefined, keepRange) }, { label: d ? errorTitle(d.group, s.table) : fingerprint }]);

  const notFound = !d && query.isError && isAxiosError(query.error) && query.error.response?.status === 404;
  if (notFound) {
    return (
      <main className="content">
        <div className="c12">
          <Empty>{s.detail.notFound}</Empty>
        </div>
      </main>
    );
  }
  return (
    <main className="content">
      {fixed && <FixedRangeBar from={fixed.from} to={fixed.to} backHref={paths.error(fingerprint)} />}
      <QueryBlock query={query} requireCluster>
        {(detail) => <ErrorDetailBody d={detail} clusterId={clusterId} range={uiRangeParams(range)} keepRange={keepRange} />}
      </QueryBlock>
    </main>
  );
}

function ErrorDetailBody({ d, clusterId, range, keepRange }: { d: ErrorGroupDetail; clusterId: string; range: TimeRangeParams; keepRange: PathRange }) {
  // 代码位置与新旧判断要调 GitHub：另取，不拖慢详情本身；调用栈与样例是内容级，没有 traces.read 时不发
  const canRead = useCan()("code.read") && !d.locks.content;
  const query = useQuery(errorCodeQuery(clusterId, d.group.fingerprint, range, canRead));
  const code = { query, canRead, clusterId, target: { namespace: d.group.namespace, service: d.group.service, env: d.group.environment } };
  const v = canRead ? query.data : undefined;
  // 报错信息写在出错那一行下面时，请求那张卡里不再重复
  const messageAbove = v?.primary != null && v.method === "stack" && v.primary.line > 0;
  const stack = d.stack && d.stack.frames.length > 0 ? d.stack : null;
  // 没有代码可列时主卡只有几行字，比右边矮一截：出错的请求接在它下面
  const shortMain = !canRead || (v !== undefined && v.primary === null);
  const requests = !d.locks.content && <RequestsCard d={d} keepRange={keepRange} messageAbove={messageAbove} wide={!stack && !shortMain} />;
  return (
    <>
      <ErrorHead d={d} clusterId={clusterId} keepRange={keepRange} />
      {shortMain ? (
        <div className="col ed-main-col">
          <MainCard d={d} code={code} />
          {requests}
        </div>
      ) : (
        <MainCard d={d} code={code} />
      )}
      <NowCard d={d} />
      {stack && <CallPathCard stack={stack} view={v} wide={shortMain} />}
      {!shortMain && requests}
      {v && <HowCard d={d} v={v} code={code} />}
    </>
  );
}
