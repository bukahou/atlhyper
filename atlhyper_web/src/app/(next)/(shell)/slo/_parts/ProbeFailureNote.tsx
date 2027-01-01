"use client";

/**
 * 探测曲线下面一行：与曲线同一段时间里最近一次没打开的是什么时候、回的什么、是谁回的（回应头 Server、内容类型与正常时比）。
 * 时段、次数与比较都由后端做好（window、failed、contentTypeMatch）；这里只按代码取文案。
 */
import type { ProbeSeries } from "@/api/probes";
import { useI18n } from "@/i18n/context";
import { fill } from "@/lib/format/template";
import { shortDateTime } from "@/lib/format/time";
import { useNow } from "@/ui/hooks/useNow";
import { Icon } from "@/ui/primitives/icons";

/** inside：这个入口从集群里面连不上、说不出外面打不打得开（后端判的 inside_blocked） */
export function ProbeFailureNote({ series, inside }: { series: ProbeSeries; inside: boolean }) {
  const { t } = useI18n();
  const now = useNow(60_000);
  const p = t.ui.slo.probes;
  const f = p.lastFailure;
  const window = p.windows[series.window] ?? series.window;
  const failure = series.lastFailure;
  if (!failure) {
    const text = series.count === 0 ? f.noAttempts : series.failed > 0 ? f.unknown : series.unverified > 0 ? (inside ? p.inside.window : f.unverified) : f.none;
    return (
      <p className="mnote" style={{ margin: "8px 16px 0" }}>
        <span className="mut2">{fill(text, { window, n: series.failed > 0 ? series.failed : series.unverified })}</span>
      </p>
    );
  }
  const parts: string[] = [fill(f.title, { window, at: shortDateTime(failure.at, now) })];
  parts.push(failure.errorType ? (p.errors[failure.errorType] ?? failure.errorType) : fill(p.status, { code: failure.statusCode }));
  const r = failure.responder;
  if (!r) {
    parts.push(failure.errorType ? "" : f.noResponder);
  } else {
    parts.push(r.server ? fill(f.server, { server: r.server }) : f.noServer);
    parts.push(r.contentType ? fill(f.contentType, { type: r.contentType }) : f.noContentType);
    parts.push(fill(f.match[r.contentTypeMatch] ?? r.contentTypeMatch, { usual: r.usualContentType }));
  }
  return (
    <p className={`mnote${r?.contentTypeMatch === "different" ? " warn" : ""}`} style={{ margin: "8px 16px 0" }}>
      <Icon name="alert" />
      <span>{parts.filter(Boolean).join(" · ")}</span>
    </p>
  );
}
