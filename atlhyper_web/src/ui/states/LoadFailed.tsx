"use client";

/**
 * 一块内容没取到：说没取到（⛔ 不说成没有）、给原因与「重试」。断着时说连不上（连上后自己刷新），集群还没上报时说还没上报；
 * 集群在上报、是存监控数据的库断了的，说数据停在几点或连不上数据源。
 * QueryBlock 用它；不经 QueryBlock 画的块（图、列表、一行字）直接用，占一行的给 line。
 * 收到的内容和这一版对不上时照画不出来的块处理（登记着，好了就自己恢复）。
 */
import { observeFailureCode, observeFailureReason } from "@/lib/observe-failure";
import { isUnreadable } from "@/lib/unreadable";
import { viewErrorCode } from "@/lib/view-error";
import { useI18n } from "@/i18n/context";
import { useConnectionStore } from "@/store/connectionStore";
import { Btn } from "@/ui/primitives/basic";
import { Icon } from "@/ui/primitives/icons";
import { Empty } from "@/ui/primitives/layout";
import { Unreadable } from "./BlockBoundary";
import { ConnectionLost } from "./Connection";
import { NoTelemetry, useNoTelemetry } from "./NoTelemetry";
import { useSignalStale } from "./Stale";

/** 取数失败的那一份查询：要它的错误与重取 */
export interface FailedQuery {
  error: unknown;
  refetch: () => unknown;
}

/** 原因：观测查询的失败码优先（更细），否则按新接口的原因代码；说不出原因时为 null */
export function useFailureReason(error: unknown): string | null {
  const { t } = useI18n();
  if (!error) return null;
  const code = viewErrorCode(error);
  return observeFailureReason(error, t.observeFailure) ?? (code ? t.ui.states.viewErrors[code] : null);
}

export function LoadFailed({ query, line, what }: { query: FailedQuery; line?: boolean; /** 没取到的是什么（一行里用） */ what?: string }) {
  const { t } = useI18n();
  const s = t.ui.states;
  const down = useConnectionStore((st) => st.down);
  const reason = useFailureReason(query.error);
  const noTelemetry = useNoTelemetry();
  const stale = useSignalStale("metrics");
  const lineText = (title: string, retry: () => void) => (
    <span className="load-failed">
      {title} <button type="button" className="ed-link" onClick={retry}>{t.ui.common.retry}</button>
    </span>
  );
  if (isUnreadable(query.error)) return <Unreadable retry={() => void query.refetch()} notice={line ? (retry) => lineText(what ?? s.loadFailed, retry) : undefined} />;
  const noSnapshot = viewErrorCode(query.error) === "no_snapshot";
  // Agent 没有接 ClickHouse（查询回 not_configured，或后端说没有装而这一块靠遥测）：不是没取到，重试也不会有
  if (observeFailureCode(query.error) === "not_configured" || (noTelemetry && noSnapshot)) {
    return line ? <span className="mut2">{s.noTelemetryShort}</span> : <NoTelemetry />;
  }
  if (noSnapshot) return line ? <span className="mut2">{stale ?? s.noSnapshot}</span> : <Empty>{stale ?? s.noSnapshot}</Empty>;
  if (line) return down ? <span className="load-failed">{s.connection.title}</span> : lineText(what ?? s.loadFailed, () => void query.refetch());
  if (down) return <div className="card-bd"><ConnectionLost /></div>;
  return (
    <div className="card-bd">
      <div className="lock">
        <Icon name="alert" />
        <b>{what ?? s.loadFailed}</b>
        {reason && <span>{reason}</span>}
        <Btn small onClick={() => void query.refetch()}>{t.ui.common.retry}</Btn>
      </div>
    </div>
  );
}
