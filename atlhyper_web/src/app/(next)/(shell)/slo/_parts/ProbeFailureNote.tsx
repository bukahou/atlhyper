"use client";

/**
 * 探测曲线下面一行：最近一次没打开的是什么时候、回的什么、是谁回的（回应头 Server、内容类型与正常时比）。
 * 比较由后端做好（contentTypeMatch）；这里只按代码取文案。
 */
import type { ProbeItem } from "@/api/probes";
import { useI18n } from "@/i18n/context";
import { fill } from "@/ui/format/template";
import { Icon } from "@/ui/primitives/icons";

type ProbeFailure = NonNullable<ProbeItem["lastFailure"]>;

export function ProbeFailureNote({ failure }: { failure: ProbeFailure | null }) {
  const { t } = useI18n();
  const p = t.ui.slo.probes;
  const f = p.lastFailure;
  if (!failure) {
    return (
      <p className="mnote" style={{ margin: "8px 16px 0" }}>
        <span className="mut2">{f.none}</span>
      </p>
    );
  }
  const parts: string[] = [fill(f.title, { at: new Date(failure.at).toLocaleString() })];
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
