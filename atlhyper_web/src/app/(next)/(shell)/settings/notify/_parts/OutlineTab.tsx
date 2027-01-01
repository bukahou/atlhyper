"use client";

/**
 * 「现在」页签：一句话说出了事会不会通知、通知谁，再是每一类事发给谁、按哪条规则、谁收不到。
 * 分类、合并、收不收得到都由后端照分发时用的规则算好，这里只写成字。没有 notify.manage 时用演示数据。
 */
import { useQuery } from "@tanstack/react-query";
import type { NotifyOutline } from "@/api/notify";
import { useI18n } from "@/i18n/context";
import { notifyOutlineQuery } from "@/queries/notify";
import { MOCK_NOTIFY_OUTLINE } from "@/mock/notify";
import { fill } from "@/lib/format/template";
import { shortDateTime } from "@/lib/format/time";
import { useNow } from "@/ui/hooks/useNow";
import { paths, type NotifyTab } from "@/lib/paths";
import type { Tone } from "@/types/tone";
import { Btn, Dot, Tag, UiLink } from "@/ui/primitives/basic";
import { Hint } from "@/ui/primitives/Hint";
import { Card } from "@/ui/primitives/layout";
import { Table } from "@/ui/primitives/table";
import { QueryBlock } from "@/ui/states/QueryBlock";
import type { Mode } from "./mode";

type Topic = NotifyOutline["topics"][number];
type Path = Topic["paths"][number];

const TONE: Record<NotifyOutline["state"], Tone> = { ok: "ok", partly: "warn", none: "crit", off: "warn" };
/** 收不到时去哪里改 */
const FIX: Partial<Record<NotifyOutline["state"], NotifyTab>> = { none: "recv", off: "policy" };

export function OutlineTab({ mode }: { mode: Mode }) {
  const real = mode === "real";
  const outline = useQuery(notifyOutlineQuery(real));
  if (!real) return <OutlineView outline={MOCK_NOTIFY_OUTLINE} />;
  return <QueryBlock query={outline}>{(o) => <OutlineView outline={o} />}</QueryBlock>;
}

function OutlineView({ outline: o }: { outline: NotifyOutline }) {
  const { t } = useI18n();
  const u = t.ui.notify;
  const s = u.outline;
  const j = t.ui.join;
  const now = useNow(60_000);
  const fix = o.state === "none" || o.state === "off" ? { tab: FIX[o.state]!, label: s.fix[o.state] } : null;
  const quiet = [o.activeSilences > 0 && fill(s.quietSilences, { n: o.activeSilences }), o.activeWindows > 0 && fill(s.quietWindows, { n: o.activeWindows })].filter(Boolean).join(j.list);
  const rows = o.topics.flatMap((topic) => (topic.on ? topic.paths : [null]).map((path, i) => ({ key: `${topic.source}-${i}`, topic, path })));
  return (
    <>
      <Card pad>
        <div className="now-say">
          <Dot tone={TONE[o.state]} />
          <h2>{fill(s.say[o.state], { names: o.reaches.map((r) => r.name).join(j.list) })}</h2>
          {fix && <Btn small href={paths.notify(fix.tab)}>{fix.label}</Btn>}
        </div>
        {quiet && <p>{fill(s.quiet, { list: quiet })}</p>}
      </Card>
      <Card title={s.title} aside={<Hint>{t.notifications.policy.incidentAlertsEnabledHint}</Hint>}>
        <Table
          label={s.title}
          columns={[
            { key: "what", header: s.what, width: "minmax(170px,1.1fr)", wrap: true },
            { key: "to", header: s.to, width: "minmax(220px,1.8fr)", wrap: true },
            { key: "why", header: s.why, width: "minmax(170px,1.2fr)", wrap: true },
          ]}
          rows={rows.map(({ key, topic, path }) => ({
            key,
            cells: {
              what: (
                <span className="stack">
                  <b className="w5">{s.topics[topic.source]}</b>
                  {path && <Scope topic={topic} path={path} />}
                </span>
              ),
              to: path ? <To path={path} /> : <span className="mut2">{s.off}</span>,
              why: path ? <Why path={path} /> : <UiLink className="mut2" href={paths.notify("policy")}>{u.tabs.policy}</UiLink>,
            },
          }))}
        />
        <div className="card-ft now-ft">
          <span>{o.lastDelivery ? fill(s.last, { when: shortDateTime(o.lastDelivery.at, now), name: o.lastDelivery.receiverName, status: t.notifications.deliveries.statusLabel[o.lastDelivery.status] }) : s.never}</span>
          {o.lastDelivery && <UiLink href={paths.notify("sent")}>{s.allSent}</UiLink>}
        </div>
      </Card>
    </>
  );
}

/** 这一条管的是哪几档严重度、哪些集群；这一类事全归这一条时不写 */
function Scope({ topic, path }: { topic: Topic; path: Path }) {
  const { t } = useI18n();
  const s = t.ui.notify.outline;
  const j = t.ui.join;
  if (topic.paths.length === 1) return null;
  const whole = topic.paths.every((p) => p.severities.length === path.severities.length);
  const clusters = [...path.clusterIds, ...(path.otherClusters ? [s.otherClusters] : [])].join(j.list);
  const severities = whole ? s.everySeverity : fill(s.severities, { list: path.severities.map((x) => t.notifications.severity[x]).join(j.list) });
  return <span className="sm mut2">{[severities, clusters].filter(Boolean).join(" · ")}</span>;
}

function To({ path }: { path: Path }) {
  const s = useI18n().t.ui.notify.outline;
  return (
    <span className="now-to">
      {path.receivers.map((r) => (
        <span key={r.id} className={r.gets ? undefined : "no"}>
          <b className="w5">{r.name}</b>
          {r.problem && <Tag tone={r.problem === "disabled" ? "" : "warn"}>{s.problem[r.problem]}</Tag>}
        </span>
      ))}
      {path.outcome !== "sends" && <span className={path.outcome === "nobody" || path.outcome === "cannot" ? "t-warn" : "mut2"}>{s.outcome[path.outcome]}</span>}
    </span>
  );
}

function Why({ path }: { path: Path }) {
  const s = useI18n().t.ui.notify.outline;
  return (
    <span className="stack">
      {path.rules.map((r) => <UiLink key={r.id} className="mut" href={paths.notify("rule")}>{fill(s.byRule, { name: r.name })}</UiLink>)}
      {path.byPolicy && <UiLink className="mut2" href={paths.notify("policy")}>{s.byPolicy}</UiLink>}
    </span>
  );
}
