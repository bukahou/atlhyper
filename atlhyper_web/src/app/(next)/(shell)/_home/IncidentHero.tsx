"use client";

/**
 * 出事时最上面那一块：谁坏成什么样（与事件页、通知同一句）、为什么、怎么办；右边画坏掉的那个数，只有坏着的一段是红的；
 * 紧跟着是提问框，问的是这一件；下面横着几步是怎么传开的，再下面是同时还有的几件。数与判断都由后端给
 */
import { useQuery } from "@tanstack/react-query";
import type { IncidentChain } from "@/api/aiops";
import type { OverviewBrief } from "@/api/insight";
import { useCan } from "@/hooks/useCan";
import { useI18n } from "@/i18n/context";
import { homeSteps, nowAmount, splitAmount } from "@/lib/incident/home";
import { causeText, rowText } from "@/lib/incident/list-row";
import { marksOnAxis, rowLines, rowName } from "@/lib/incident/spread";
import { notFetched } from "@/lib/view-error";
import { incidentChainQuery, incidentDetailQuery } from "@/queries/aiops";
import { homeAppsQuery } from "@/queries/overview";
import { plansQuery } from "@/queries/plans";
import { SpreadLane } from "@/ui/charts/SpreadLane";
import { fill } from "@/lib/format/template";
import { clockText, seriesCrossesDays, shortDateTime } from "@/lib/format/time";
import { useNow } from "@/ui/hooks/useNow";
import { useLockText } from "@/ui/hooks/useLockText";
import { durationLabel } from "@/lib/incident/format";
import { OwnerActs } from "@/ui/incidents/OwnerActs";
import { useSpreadIdentity } from "@/ui/incidents/useSpreadIdentity";
import { useWhatTexts } from "@/ui/incidents/useWhat";
import { usePhraseText } from "@/ui/insight/usePhraseText";
import { paths } from "@/lib/paths";
import { plansWaitingText } from "@/ui/plans/waiting-text";
import { Btn, Dot, Pill, Skeleton, UiLink } from "@/ui/primitives/basic";
import { LoadFailed } from "@/ui/states/LoadFailed";
import { HomeAsk } from "./HomeAsk";

const FIGURE_HEIGHT = 210;

export function IncidentHero({ brief: b, clusterId, id }: { brief: OverviewBrief; clusterId: string; id: string }) {
  const { t } = useI18n();
  const h = t.ui.home;
  const c = h.now;
  const now = useNow(60_000);
  const phrase = usePhraseText();
  const what = useWhatTexts();
  const x = b.lead?.incident;
  const live = b.pill === "incident";
  const said = x ? rowText(x, live, what) : { title: phrase(b.title), notes: [] };
  const [before, amount, after] = splitAmount(said.title, x?.what, what.copy);
  const since = b.since ? durationLabel((now.getTime() - Date.parse(b.since)) / 1000, t.ui.incidents.duration) : "";
  const detail = useQuery(incidentDetailQuery(id));
  const chain = useQuery(incidentChainQuery(id));
  const apps = useQuery(homeAppsQuery(clusterId));
  const fine = apps.data?.fine ?? null;
  return (
    <section className="card g-now bad c12">
      <div className="g-now-top">
        <div>
          <Pill tone={live ? "crit" : "warn"} pulse={live}>{!since ? c.pill.liveNoSince : fill(live ? c.pill.live : c.pill.clearing, { d: since })}</Pill>
          <h1>{before}{amount && <em>{amount}</em>}{after}</h1>
          <p className="g-hit">{[...said.notes, ...b.body.map(phrase)].join(what.copy.sep)}</p>
          {b.unavailable.length > 0 && <p className="mut2 sm">{fill(h.partial, { parts: b.unavailable.map((p) => h.parts[p] ?? p).join(t.ui.join.list) })}</p>}
          <WhyAndTodo brief={b} clusterId={clusterId} id={id} now={now} />
          <div className="hero-act">
            <Btn variant="primary" href={paths.incident(id)}>{c.see}</Btn>
            {detail.data ? <OwnerActs incidentId={id} actions={detail.data.ownerActions} ownerVersion={detail.data.ownerVersion} /> : detail.isError && <LoadFailed query={detail} line />}
          </div>
        </div>
        <div className="g-now-fig">
          {chain.data ? <Figure chain={chain.data} brief={b} now={now} /> : chain.isError ? <LoadFailed query={chain} /> : <Skeleton width="100%" />}
        </div>
      </div>
      <HomeAsk brief={b} about={{ id, subject: said.title }} />
      {chain.data && <Steps chain={chain.data} fine={fine} now={now} />}
      {b.others.length > 0 && (
        <div className="g-now-more">
          <b>{fill(c.others, { n: b.others.length + b.othersMore })}</b>
          {b.others.map((o) => (
            <UiLink key={o.id} href={paths.incident(o.id)}><Dot tone="warn" />{rowText(o, !o.clearing, what).title}</UiLink>
          ))}
          {b.othersMore > 0 && <UiLink href={paths.incidents()}>{fill(c.othersMore, { n: b.othersMore })}</UiLink>}
        </div>
      )}
    </section>
  );
}

/** 为什么、怎么办各一行；没有权限看结论的只写查到哪一步，锁住的说法只写一处。方案没取到时写不知道有没有在等的 */
function WhyAndTodo({ brief: b, clusterId, id, now }: { brief: OverviewBrief; clusterId: string; id: string; now: Date }) {
  const { t } = useI18n();
  const c = t.ui.home.now;
  const g = t.ui.glance;
  const can = useCan();
  const lock = useLockText("ai.analyze");
  const readable = can("ai.analyze");
  const allowed = can("commands.read");
  const plans = useQuery({ ...plansQuery(clusterId, id), enabled: allowed });
  const waiting = plansWaitingText(allowed ? (plans.data?.plans ?? []).filter((p) => p.status === "proposed") : [], g.todo);
  const plansUnknown = allowed && notFetched(plans);
  const cause = b.lead?.incident.cause;
  // 没查清的先说最可能的，还差什么在事件页看
  const why = readable && cause?.state === "unclear" && cause.statement ? { text: fill(g.why.likely, { s: cause.statement }), gap: "", dim: false } : causeText({ cause }, !readable, false, t.ui.incidentList);
  const clear = readable && cause ? g.why.clear[cause.state] : "";
  const earlier = b.lead?.earlierAt ? fill(c.earlier, { at: shortDateTime(b.lead.earlierAt, now) }) : "";
  const quick = cause?.state === "quick" || cause?.state === "quick_unclear";
  const small = [why.dim && !(quick && cause.statement) ? "" : clear, why.gap, earlier].filter(Boolean).join(" · ");
  const advice = b.lead?.advice || (cause?.state === "running" || cause?.state === "none" || quick ? c.advicePending : c.adviceNone);
  return (
    <dl className="g-qa">
      <dt>{c.why}</dt>
      <dd>
        {why.text || c.causeNone}
        {readable ? small && <small>{small}</small> : <small>{lock.title}</small>}
      </dd>
      {(readable || waiting || plansUnknown) && (
        <>
          <dt>{c.todo}</dt>
          <dd>
            {waiting ? <UiLink className="ed-link" href={`${paths.incident(id)}#incident-plans`}>{waiting}</UiLink> : readable && advice}
            {plansUnknown && <small><LoadFailed query={plans} line what={t.ui.states.notFetched.plans} /></small>}
          </dd>
        </>
      )}
    </dl>
  );
}

function useRowText(now: Date) {
  const { t } = useI18n();
  return (row: IncidentChain["spread"]["rows"][number]) =>
    rowLines(row, now, { copy: t.ui.glance.spread, metrics: t.ui.incidents.chain.metric, types: t.ui.incidents.subjectType, units: t.ui.services.units, delay: t.ui.incidents.chain.delay });
}

/** 坏掉的那个数：右上角写现在多少（坏的不是一个数的写还剩几个、从几点起） */
function Figure({ chain, brief: b, now }: { chain: IncidentChain; brief: OverviewBrief; now: Date }) {
  const { t } = useI18n();
  const c = t.ui.home.now;
  const lines = useRowText(now);
  const identity = useSpreadIdentity();
  const row = chain.spread.rows[0];
  if (!row) return <div className="empty">{t.ui.glance.spread.empty}</div>;
  const text = lines(row);
  const current = nowAmount(row, b.lead?.incident.what, t.ui.what);
  const [from, to] = [Date.parse(chain.window.from), Date.parse(chain.window.to)];
  const label = fill(c.figure, { name: rowName(row, t.ui.incidents.subjectType), metric: text.sub });
  return (
    <>
      <div className="g-fig-hd">
        <span>{label}</span>
        <strong>{current || text.value}{current && <small>{c.now}</small>}</strong>
      </div>
      <SpreadLane row={row} times={chain.timestamps} window={chain.window} marks={marksOnAxis(chain, t.ui.glance.spread.marks)} label={label} hue={identity(row)?.color} height={FIGURE_HEIGHT} />
      <div className="g-fig-ax">{[from, to].map((v) => <span key={v}>{clockText(v, seriesCrossesDays([from, to]))}</span>)}</div>
    </>
  );
}

function Steps({ chain, fine, now }: { chain: IncidentChain; fine: number | null; now: Date }) {
  const { t } = useI18n();
  const lines = useRowText(now);
  const steps = homeSteps(chain.spread, fine, {
    copy: t.ui.home.now.steps,
    listSep: t.ui.glance.facts.listSep,
    name: (row) => rowName(row, t.ui.incidents.subjectType),
    at: (iso) => (new Date(iso).toDateString() === now.toDateString() ? shortDateTime(iso, now).slice(-5) : shortDateTime(iso, now)),
    sub: (row) => { const l = lines(row); return [l.sub, l.value].filter(Boolean).join(" · "); },
  });
  return (
    <ol className="g-path" aria-label={t.ui.glance.spread.title}>
      {steps.map((s) => (
        <li key={s.tone} className={s.tone === "ok" ? "fine" : ""}>
          <time><Dot tone={s.tone} />{s.when}</time>
          <b>{s.title}</b>
          {s.sub && <small>{s.sub}</small>}
        </li>
      ))}
    </ol>
  );
}
