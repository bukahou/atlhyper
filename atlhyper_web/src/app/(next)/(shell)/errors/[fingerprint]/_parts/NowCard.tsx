"use client";

/**
 * 侧卡「现在怎么样」：几次、最近一次与占服务请求的百分比、每个时段几次；同一段时间被终止的容器；都出在哪、版本、以前出现过几回（点开看每一回）；
 * 挂着的事件与它查到哪一步。访客也看得到（调查查到哪一步要 ai.analyze，后端按权限给）。
 */
import { subjectNameOf } from "@/lib/incident/object-name";
import type { ErrorGroupDetail } from "@/api/errors";
import { useI18n } from "@/i18n/context";
import { atText, episodeRange, incidentNote, podTail, recurrenceText, shareRows } from "@/ui/errors/detail";
import { ErrorBars } from "@/ui/errors/ErrorBars";
import { bucketTimes } from "@/ui/errors/format";
import { grouped } from "@/lib/format/number";
import { fill } from "@/lib/format/template";
import { ago, shortDateTime } from "@/lib/format/time";
import { useNow } from "@/ui/hooks/useNow";
import { paths } from "@/lib/paths";
import { MeterValue, UiLink } from "@/ui/primitives/basic";

export function NowCard({ d }: { d: ErrorGroupDetail }) {
  const { t } = useI18n();
  const x = t.ui.errors.detail.now;
  const now = useNow(60_000);
  const g = d.group;
  const versions = shareRows(d.dimensions, d.dimensionsOnly, g.count).filter((r) => r.field === "version");
  const share = g.affectedRequests.count === g.count ? fill(x.share, { pct: g.affectedRequests.pct }) : fill(x.shareCount, { n: grouped(g.affectedRequests.count), pct: g.affectedRequests.pct });
  // 百分比是 0 = 不知道这个服务的请求数，或不到 0.1%：不写
  const facts = [fill(x.last, { ago: ago(g.lastSeen, now, t.ui.time.ago), at: shortDateTime(g.lastSeen, now) }), !d.quiet && g.affectedRequests.pct > 0 && share].filter(Boolean).join(" · ");
  return (
    <aside className="card ed-side">
      <div className="ed-now">
        <strong>
          {grouped(g.count)}
          <small>{x.unit}</small>
        </strong>
        <p>{d.quiet ? `${x.quiet} · ${facts}` : facts}</p>
        <ErrorBars
          counts={g.series}
          times={bucketTimes(d.from, d.stepSeconds, g.series.length)}
          end={d.to}
          label={x.bars}
          title={(at, n) => fill(x.bar, { at, n: grouped(n) })}
          muted={g.class === "client"}
        />
      </div>
      <dl className="ed-kv">
        {d.kills.length > 0 && (
          <div className="wide">
            <dt>{x.killed}</dt>
            <dd>
              <ul>
                {d.kills.map((k) => <li key={`${k.pod}/${k.container}/${k.at}`}>{fill(x.kill, { at: shortDateTime(k.at, now), pod: k.pod, reason: k.reason })}</li>)}
              </ul>
            </dd>
          </div>
        )}
        <div>
          <dt>{x.where}</dt>
          <dd>
            {atText(d.concentration, x.at)}
            {d.concentration.pod && <span className="mono xs mut brk">{d.concentration.pod}</span>}
            {d.dimensions.length > 0 && (
              <details className="ed-more">
                <summary>{x.shares}</summary>
                {d.dimensions.map((r) => (
                  <div key={`${r.field}/${r.value}`} className="dep">
                    <span className="mono clip" title={r.value}>{`${x.fields[r.field] ?? r.field} ${r.field === "pod" ? podTail(r.value) : r.value.split("@")[0]}`}</span>
                    <MeterValue value={r.pct}>{r.pct}%</MeterValue>
                    <em>{grouped(r.count)}</em>
                  </div>
                ))}
              </details>
            )}
          </dd>
        </div>
        <div>
          <dt>{x.version}</dt>
          <dd>
            {versions.length === 0 ? "—" : versions.map((r) => (
              <span key={r.value} className="mono brk" title={r.value}>{r.value.split("@")[0]}{versions.length > 1 && ` · ${r.pct}%`}</span>
            ))}
          </dd>
        </div>
        <div>
          <dt>{x.earlier}</dt>
          <dd>
            {recurrenceText(d.recurrence, g.firstSeen, x, now)}
            {d.episodes.length > 1 && (
              <details className="ed-more">
                <summary>{x.episodes}</summary>
                <ul className="ed-eps">
                  {d.episodes.map((e) => (
                    <li key={e.startedAt}>
                      <span>{fill(x.episode, { range: episodeRange(e, x, now), n: grouped(e.count) })}</span>
                      {e.incidentId && <UiLink className="ed-link" href={paths.incident(e.incidentId)}>{x.openIncident}</UiLink>}
                    </li>
                  ))}
                </ul>
              </details>
            )}
          </dd>
        </div>
      </dl>
      {d.incident && (
        <UiLink className="ed-inc" href={paths.incident(d.incident.id)}>
          <span>
            {fill(x.incident, { subject: subjectNameOf(d.incident, t.ui.what), state: t.ui.incidents.state[d.incident.state] ?? d.incident.state })}
            {incidentNote(d.incident, x) && <small>{incidentNote(d.incident, x)}</small>}
          </span>
          <span>{x.openIncident}</span>
        </UiLink>
      )}
    </aside>
  );
}
