"use client";

/**
 * 总览顶上的简报：左边状态、标题、正文与按钮（都按后端的代码拼），右边有事件时是那起事件的故障链，平静时是全站 P95；
 * 下面是建议的问题（点了打开对话）。
 */
import { useRouter } from "next/navigation";
import { useCan } from "@/hooks/useCan";
import { useConnectionStore } from "@/store/connectionStore";
import { viewErrorCode } from "@/lib/view-error";
import { AskBox } from "@/ui/ask/AskBox";
import type { UseQueryResult } from "@tanstack/react-query";
import { useQuery } from "@tanstack/react-query";
import type { OverviewBrief } from "@/api/insight";
import { useI18n } from "@/i18n/context";
import { incidentChainQuery } from "@/queries/aiops";
import { ChainChart } from "@/ui/charts/ChainChart";
import { TimeChart } from "@/ui/charts/TimeChart";
import { windowText } from "@/ui/format/window";
import { msText } from "@/ui/format/number";
import { fill } from "@/ui/format/template";
import { shortDateTime } from "@/ui/format/time";
import { useNow } from "@/ui/hooks/useNow";
import { delayLabel, durationLabel } from "@/ui/incidents/format";
import { setAskDraft } from "@/ui/ask/pending";
import { memberHref } from "@/ui/incidents/links";
import { useChainLanes } from "@/ui/incidents/useChainLanes";
import { usePhraseText } from "@/ui/insight/usePhraseText";
import { Btn, Pill, Skeleton, UiLink } from "@/ui/primitives/basic";
import { Icon } from "@/ui/primitives/icons";
import { paths } from "@/ui/paths";
import { LoadFailed } from "@/ui/states/LoadFailed";
import { useNoTelemetry } from "@/ui/states/NoTelemetry";
import { useLockText } from "@/ui/hooks/useLockText";

const TONE = { ok: "ok", warn: "warn", crit: "crit" } as const;

function HeroChain({ incidentId }: { incidentId: string }) {
  const { t } = useI18n();
  const h = t.ui.home;
  const c = t.ui.incidents.chain;
  const chain = useQuery(incidentChainQuery(incidentId));
  const router = useRouter();
  const lanes = useChainLanes(true);
  const x = chain.data;
  return (
    <>
      <div className="chart-hd">
        <div>
          <b>{h.chain.title}</b>
          <span>{h.chain.sub}</span>
        </div>
        {x?.propagationSeconds != null && (
          <div className="big">
            <strong>{delayLabel(x.propagationSeconds, c.delay)}</strong>
            <em className="crit">
              <i />
              {h.chain.fromRoot}
            </em>
          </div>
        )}
      </div>
      {x ? (
        x.lanes.length > 0 ? (
          <ChainChart compact rowH={40} lanes={lanes(x)} times={x.timestamps} label={h.chain.title} onSelect={(k) => router.push(paths.incident(incidentId, x.lanes[k].entity.key))} />
        ) : (
          <div className="empty">{c.empty}</div>
        )
      ) : chain.isError ? (
        <LoadFailed query={chain} />
      ) : (
        <Skeleton width="100%" />
      )}
    </>
  );
}

/** 这张图看最近一小时（与后端给的分钟数一致）；主控刚启动、还没攒满时左边空着 */
const P95_SPAN_MS = 3600_000;

function HeroP95({ brief }: { brief: OverviewBrief }) {
  const { t } = useI18n();
  const noTelemetry = useNoTelemetry();
  const h = t.ui.home;
  const p95 = brief.kpis.find((k) => k.key === "p95");
  const points = (p95?.series ?? []).flatMap((v, i) => (v === null || v === undefined || !brief.minutes[i] ? [] : [{ t: Date.parse(brief.minutes[i]), v }]));
  const last = brief.minutes.at(-1);
  const to = last ? Date.parse(last) : undefined;
  return (
    <>
      <div className="chart-hd">
        <div>
          <b>{h.p95.title}</b>
          <span>{fill(h.p95.sub, { window: windowText(brief.window, h.win) })}</span>
        </div>
        {p95?.value != null && (
          <div className="big">
            <strong>{msText(p95.value, t.ui.services.units)}</strong>
          </div>
        )}
      </div>
      <TimeChart
        span={to === undefined ? undefined : { from: to - P95_SPAN_MS, to }}
        points={points}
        format={(v) => msText(v, t.ui.services.units)}
        label={h.p95.title}
        // 有现在的数、没有曲线：主控刚启动，曲线从启动后开始记
        empty={noTelemetry ? t.ui.states.noTelemetryShort : p95?.value != null ? h.p95.filling : fill(h.p95.empty, { window: windowText(brief.window, h.win) })}
      />
    </>
  );
}

/** 点名的对象：服务到服务详情，其余同事件成员的去处；没有页面的只写名字 */
function EntityLink({ entity: e }: { entity: NonNullable<OverviewBrief["anomalies"]>["items"][number] }) {
  const href = e.type === "service" && e.namespace ? paths.service(e.namespace, e.name) : memberHref(e.type, e.namespace, e.name, e.host);
  const label = e.host ?? (e.namespace && e.type !== "node" ? `${e.namespace}/${e.name}` : e.name);
  return href ? <UiLink href={href}>{label}</UiLink> : <span>{label}</span>;
}

export function BriefHero({ query, tz }: { query: UseQueryResult<OverviewBrief>; tz: string }) {
  const { t } = useI18n();
  const h = t.ui.home;
  const text = usePhraseText();
  const now = useNow(60_000);
  const router = useRouter();
  const can = useCan();
  const askLock = useLockText("ai.chat", "do");
  const down = useConnectionStore((st) => st.down);
  // 总览的提问框：带着问题去提问页（与下面的建议问题同一个流程）
  const ask = (q: string) => {
    setAskDraft(q);
    router.push(paths.ask());
  };
  const b = query.data;
  if (!b) {
    return (
      <section className="hero c12">
        <div className="hero-l">{query.isPending ? <Skeleton width="60%" /> : <p className="hero-p">{!down && viewErrorCode(query.error) === "no_snapshot" ? h.unavailable : <LoadFailed query={query} line what={h.loadFailed} />}</p>}</div>
      </section>
    );
  }
  // 风险已回落、正在确认时徽章不闪（后端换了徽章种类）
  const incident = b.state === "incident" && b.pill === "incident";
  const since = b.since ? durationLabel((now.getTime() - Date.parse(b.since)) / 1000, t.ui.incidents.duration) : null;
  // 徽章说哪一种由后端定（与标题同一个判断），这里只按它取模板
  const [withSince, noSince] = {
    incident: [h.pill.incident, h.pill.incidentNoSince],
    clearing: [h.pill.clearing, h.pill.clearing],
    all_clear: [h.pill.calm, h.pill.calmNoSince],
    watch: [h.pill.watch, h.pill.watchNoSince],
    learning: [h.pill.learning, h.pill.learning],
    unknown: [h.pill.unknown, h.pill.unknownNoSince],
  }[b.pill];
  const pill = since ? fill(withSince, { d: since }) : noSince;
  return (
    <section className="hero c12" data-tone={b.tone}>
      <div className="hero-l">
        <div className="hero-meta">
          <span className="aitag">
            <Icon name="spark" />
            {h.aitag}
          </span>
          <span>
            {fill(h.generated, { time: shortDateTime(b.generatedAt, now) })}
            {b.basis.length > 0 && ` · ${h.basisLead} ${b.basis.map((x) => h.basis[x] ?? x).join(t.ui.join.list)}`}
            {/* 「最近 7 天」按取简报时带的设备时区切天（后端按它算） */}
            {` · ${fill(h.dayZone, { tz })}`}
          </span>
        </div>
        <Pill tone={TONE[b.tone]} pulse={incident}>
          {pill}
        </Pill>
        <h1>{text(b.title)}</h1>
        {b.anomalies && (
          <p className="hero-who">
            {b.anomalies.items.map((e) => (
              <EntityLink key={`${e.type}/${e.namespace}/${e.name}`} entity={e} />
            ))}
            {b.anomalies.more > 0 && <span>{fill(h.anomaliesMore, { n: b.anomalies.more })}</span>}
          </p>
        )}
        {b.body.length > 0 && <p className="hero-p">{b.body.map(text).join(t.ui.join.sentence)}</p>}
        {b.unavailable.length > 0 && <p className="mut2">{fill(h.partial, { parts: b.unavailable.map((x) => h.parts[x] ?? x).join(t.ui.join.list) })}</p>}
        <div className="hero-act">
          {incident && b.incidentId ? (
            <Btn variant="primary" href={paths.incident(b.incidentId)}>
              {h.actions.viewIncident}
            </Btn>
          ) : (
            <Btn variant="primary" href={paths.incidents()}>
              {h.actions.incidents}
            </Btn>
          )}
          <Btn href={paths.ask()} icon="spark" onClick={incident && b.incidentId ? () => setAskDraft(fill(t.ui.incidents.investigation.followUpQ, { id: b.incidentId ?? "", subject: text(b.title) })) : undefined}>
            {incident ? h.actions.ask : h.actions.askCalm}
          </Btn>
        </div>
      </div>
      <div className="hero-r">{incident && b.incidentId ? <HeroChain incidentId={b.incidentId} /> : <HeroP95 brief={b} />}</div>
      <div className="hero-ask">
        <AskBox placeholder={can("ai.chat") ? h.askPlaceholder : fill(h.askLocked, { need: askLock.need })} disabled={!can("ai.chat")} onSend={ask} />
        <div className="chips">
          {b.suggestions.map((s) => (
            <UiLink key={s.code} className="chip" href={paths.ask()} onClick={() => setAskDraft(text(s))}>
              {text(s)}
            </UiLink>
          ))}
        </div>
      </div>
    </section>
  );
}
