"use client";

/**
 * 设计规范（/kit）：颜色、颜色怎么用、字、组件、每一页的骨架、怎么说话、页面的各种状态、AtlHyper 正在调查、提示条。
 * 给开发和验收用，正式的主控里没有这一页（scripts/pack-pages.mjs）。用的就是页面上的那一份部件和样式。
 */
import { useState } from "react";
import { toast } from "sonner";
import { useI18n } from "@/i18n/context";
import { Btn, Chip, Kbd, LockedBtn, Meter, MeterValue, Pill, Seg, Spinner, Switch, Tag } from "@/ui/primitives/basic";
import { Card, PageHeader } from "@/ui/primitives/layout";
import { Icon } from "@/ui/primitives/icons";
import { useCrumbs } from "@/ui/shell/crumbs";
import { paths } from "@/lib/paths";

const SWATCHES = ["bg", "surface", "raised", "fg", "fg2", "fg3", "accent", "series", "s2", "s3", "crit", "warn", "ok"] as const;
const TYPE_SCALE: { size: number; weight: number; mono?: boolean }[] = [
  { size: 32, weight: 600 },
  { size: 22, weight: 600 },
  { size: 14, weight: 400 },
  { size: 13, weight: 400 },
  { size: 13, weight: 500, mono: true },
  { size: 11.5, weight: 500 },
];
/** 「数据旧了」示意用的一段折线（装饰，不是数据） */
const STALE_LINE = "0,18 10,16 20,17 30,12 40,14 50,9 60,11 70,8 80,10 90,7 100,9";

function Rule({ bad, good }: { bad: string; good: string }) {
  return (
    <div className="rl">
      <span className="mut2">{bad}</span>
      <Icon name="right" />
      <b>{good}</b>
    </div>
  );
}

function StateCase({ title, desc, children }: { title: string; desc: string; children: React.ReactNode }) {
  return (
    <div className="stx">
      <h3>{title}</h3>
      <p>{desc}</p>
      <div className="stbox">{children}</div>
    </div>
  );
}

export default function KitPage() {
  const { t } = useI18n();
  const k = t.ui.kit;
  useCrumbs([{ label: k.title }]);
  const [view, setView] = useState<"list" | "graph">("list");
  const [on, setOn] = useState(true);
  const c = k.stateCases;
  return (
    <main className="content">
      <PageHeader className="c12" title={k.title} desc={k.desc} />

      <Card className="c12" title={k.colors} aside={<span>{k.colorsAside}</span>}>
        <div className="card-bd swts">
          {SWATCHES.map((v) => (
            <div className="swt" key={v}>
              <i style={{ background: `var(--${v})` }} />
              <b>{k.swatches[v][0]}</b>
              <span className="mono">{`--${v}`}</span>
              <small>{k.swatches[v][1]}</small>
            </div>
          ))}
        </div>
      </Card>

      <Card className="c6" title={k.colorRules}>
        <div className="card-bd rls">
          {k.colorRuleList.map(([bad, good]) => <Rule key={bad} bad={bad} good={good} />)}
        </div>
      </Card>

      <Card className="c6" title={k.type} aside={<span>{k.typeAside}</span>}>
        <div className="card-bd tys">
          {TYPE_SCALE.map((ts, i) => (
            <div className="ty" key={i}>
              <span style={{ font: `${ts.weight} ${ts.size}px/1.3 var(${ts.mono ? "--f-mono" : "--f-ui"})` }}>{k.typeSamples[i][0]}</span>
              <small>{`${k.px.replace("{n}", String(ts.size))} · ${k.typeSamples[i][1]}`}</small>
            </div>
          ))}
        </div>
      </Card>

      <Card className="c12" title={k.components} aside={<span>{k.componentsAside}</span>}>
        <div className="card-bd kits">
          <div>
            <h3>{k.buttons}</h3>
            <div className="row wrap">
              <Btn variant="primary">{k.buttonSamples.primary}</Btn>
              <Btn>{k.buttonSamples.normal}</Btn>
              <Btn variant="ghost">{k.buttonSamples.ghost}</Btn>
              <Btn small>{k.buttonSamples.small}</Btn>
              <Btn small variant="danger">{k.buttonSamples.danger}</Btn>
              <LockedBtn title={t.ui.states.lockedDo}>{k.buttonSamples.locked}</LockedBtn>
            </div>
          </div>
          <div>
            <h3>{k.states}</h3>
            <div className="row wrap">
              <Pill tone="crit" pulse>{k.stateSamples.active}</Pill>
              <Pill tone="warn">{k.stateSamples.warn}</Pill>
              <Pill tone="ok">{k.stateSamples.ok}</Pill>
              <Tag tone="crit">{k.stateSamples.slow}</Tag>
              <Tag tone="warn">{k.stateSamples.affected}</Tag>
              <Tag>{k.stateSamples.ok}</Tag>
              <Tag line>shop</Tag>
            </div>
          </div>
          <div>
            <h3>{k.filters}</h3>
            <div className="row wrap">
              <Chip on>
                {k.filterSamples.all} <b>9</b>
              </Chip>
              <Chip>
                {k.filterSamples.active} <b>1</b>
              </Chip>
              <Seg label={k.filters} value={view} onChange={setView} options={[{ value: "list", label: k.filterSamples.list }, { value: "graph", label: k.filterSamples.graph }]} />
              <Switch on={on} onChange={setOn} label={k.filters} />
              <Switch on={false} label={k.filters} />
              <Kbd>⌘K</Kbd>
            </div>
          </div>
          <div>
            <h3>{k.inputs}</h3>
            <div className="row wrap">
              <input className="input" style={{ maxWidth: 240 }} placeholder={k.inputPlaceholder} aria-label={k.inputPlaceholder} />
              <label className="ask-box" style={{ flex: 1, minWidth: 220 }}>
                <Icon name="spark" />
                <input type="text" placeholder={k.askPlaceholder} aria-label={k.askPlaceholder} />
                <button type="button" aria-label={k.send} title={k.send}>
                  <Icon name="up" />
                </button>
              </label>
            </div>
          </div>
          <div>
            <h3>{k.meters}</h3>
            <div className="row wrap" style={{ gap: 18 }}>
              <span style={{ width: 180 }}>
                <MeterValue value={34}>34%</MeterValue>
              </span>
              <span style={{ width: 180 }}>
                <MeterValue value={93} tone="warn">93%</MeterValue>
              </span>
              <span className="bars" style={{ width: 200 }}>
                {Array.from({ length: 24 }, (_, i) => <i key={i} className={i === 9 ? "warn" : i === 23 ? "crit" : ""} />)}
              </span>
              <Meter value={60} />
            </div>
          </div>
        </div>
      </Card>

      <Card className="c6" title={k.skeleton} aside={<span>{k.skeletonAside}</span>}>
        <div className="card-bd">
          <ol className="howto">
            {k.skeletonSteps.map(([title, body]) => (
              <li key={title}>
                <b>{title}</b>
                <span>{body}</span>
              </li>
            ))}
          </ol>
        </div>
      </Card>

      <Card className="c6" title={k.voice} aside={<span>{k.voiceAside}</span>}>
        <div className="card-bd rls">
          {k.voiceRules.map(([bad, good]) => <Rule key={bad} bad={bad} good={good} />)}
        </div>
      </Card>

      <Card className="c12" title={k.pageStates} aside={<span>{k.pageStatesAside}</span>}>
        <div className="card-bd sts">
          <StateCase title={c.loading[0]} desc={c.loading[1]}>
            <div className="skel" style={{ width: "40%" }} />
            <div className="skel" />
            <div className="skel" style={{ width: "80%" }} />
          </StateCase>
          <StateCase title={c.empty[0]} desc={c.empty[1]}>
            <div className="empty">{k.emptySample}</div>
          </StateCase>
          <StateCase title={c.error[0]} desc={c.error[1]}>
            <div className="lock">
              <Icon name="alert" />
              <b>{k.errorSample[0]}</b>
              <span>{k.errorSample[1]}</span>
              <Btn small onClick={() => toast(t.ui.common.retry)}>{t.ui.common.retry}</Btn>
            </div>
          </StateCase>
          <StateCase title={c.locked[0]} desc={c.locked[1]}>
            <div className="lock">
              <Icon name="lock" />
              <b>{k.lockedSample[0]}</b>
              <span>{k.lockedSample[1]}</span>
              <Btn small href={paths.login(paths.kit())}>{t.ui.common.login}</Btn>
            </div>
          </StateCase>
          <StateCase title={c.stale[0]} desc={c.stale[1]}>
            <div className="stale">
              <Tag tone="warn">{k.staleSample}</Tag>
              <svg viewBox="0 0 100 24" preserveAspectRatio="none" style={{ width: "100%", height: 40 }} aria-hidden>
                <polyline points={STALE_LINE} fill="none" stroke="var(--fg3)" strokeWidth="1.5" vectorEffect="non-scaling-stroke" />
              </svg>
            </div>
          </StateCase>
          <StateCase title={c.notInstrumented[0]} desc={c.notInstrumented[1]}>
            <div className="lock">
              <Icon name="info" />
              <b>{k.notInstrumentedSample[0]}</b>
              <span>{k.notInstrumentedSample[1]}</span>
              <Btn small>{k.notInstrumentedSample[2]}</Btn>
            </div>
          </StateCase>
          <StateCase title={c.noCluster[0]} desc={c.noCluster[1]}>
            <div className="lock">
              <Icon name="server" />
              <b>{t.ui.states.noClusterTitle}</b>
              <span>{t.ui.states.noClusterDesc}</span>
              <Btn small variant="primary" href={paths.settings("clusters")}>{t.ui.states.goRegister}</Btn>
            </div>
          </StateCase>
          <StateCase title={c.lost[0]} desc={c.lost[1]}>
            <div className="lock">
              <Icon name="alert" />
              <b>{t.ui.states.connection.title}</b>
              <span>{t.ui.states.connection.autoRetry}</span>
            </div>
          </StateCase>
        </div>
      </Card>

      <Card className="c7" title={k.investigating} aside={<span>{k.investigatingAside}</span>}>
        <div className="card-bd">
          <ol className="steps" style={{ margin: 0 }}>
            {k.investigatingSteps.map(([title, body, source], i) => (
              <li key={title} className={i === 2 ? "run" : i === 3 ? "wait" : undefined}>
                {i < 2 ? <Icon name="check" /> : i === 2 ? <Spinner /> : <i className="dot" />}
                <div>
                  <b>{title}</b>
                  {body && <span>{body}</span>}
                </div>
                <em>{source}</em>
              </li>
            ))}
          </ol>
          <div className="skel" style={{ marginTop: 16, width: "55%" }} />
          <div className="skel" />
        </div>
      </Card>

      <Card className="c5" title={k.toasts} aside={<span>{k.toastsAside}</span>}>
        <div className="card-bd">
          <p className="sm mut">{k.toastLead}</p>
          {k.toastSamples.map((s) => (
            <div className="toastdemo" key={s}>{s}</div>
          ))}
          <p className="sm mut" style={{ marginTop: 10 }}>{k.toastFailure}</p>
          <Btn small onClick={() => toast(k.toastSamples[0])}>{k.toastTry}</Btn>
        </div>
      </Card>
    </main>
  );
}
