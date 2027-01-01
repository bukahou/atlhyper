"use client";

/**
 * 服务详情「接入体检」：平时收成一行写几项报了、几项缺，点开看每一项。Agent 每 10 分钟自查一次这个服务按 OpenTelemetry 语义约定报了哪些属性与指标，后端判定每一项。
 * 状态、受影响的功能、说明都按后端给的代码取文案；说明分「标准」与「AtlHyper 的约定（不是标准）」两种标。
 * 「收到了但不认识的名字」后端按权限裁剪（hidden），这里只照着显示。
 */
import { useMutation, useQuery } from "@tanstack/react-query";
import { toast } from "sonner";
import type { ConformanceItem, ConformanceNote, ConformanceView } from "@/api/conformance";
import { useI18n } from "@/i18n/context";
import { useCan } from "@/hooks/useCan";
import { useCurrentCluster } from "@/hooks/useCurrentCluster";
import { retryAfterSeconds, viewErrorCode } from "@/lib/view-error";
import { recheckConformanceMutation, serviceConformanceQuery } from "@/queries/conformance";
import { fill } from "@/lib/format/template";
import { shortDateTime } from "@/lib/format/time";
import { useScrollToHash } from "@/ui/hooks/useScrollToHash";
import type { Tone } from "@/types/tone";
import { Btn, Pill, Tag } from "@/ui/primitives/basic";
import { FoldCard } from "@/ui/primitives/FoldCard";
import { Card, CardBody } from "@/ui/primitives/layout";
import { Table } from "@/ui/primitives/table";
import { LoadFailed } from "@/ui/states/LoadFailed";
import { LockedAction, NeedText } from "@/ui/states/Locked";
import { QueryBlock } from "@/ui/states/QueryBlock";

/** 卡的锚点（服务清单的接入体检一览点进来带 #conformance） */
const CARD_ID = "conformance";

const GRADE_TONE: Record<ConformanceItem["grade"], Tone> = { ok: "ok", legacy: "warn", missing: "crit", not_applicable: "" };

function useConformanceText() {
  const { t } = useI18n();
  const c = t.ui.conformance;
  // 码表按规格的枚举补全（少键编译不过）；运行时仍兜底原样显示码（前后端版本不一致时）
  const label = <K extends string>(map: Record<K, string>, code: K) => map[code] ?? code;
  return { t, c, label };
}

/** 一条说明：文案（带参数时填进去）+ 依据的标签 */
function NoteLine({ note }: { note: ConformanceNote }) {
  const { c, label } = useConformanceText();
  const params: Record<string, string> = { ...(note.params ?? {}) };
  for (const k of ["type", "want"]) if (params[k]) params[k] = c.metricTypes[params[k]] ?? params[k];
  return (
    <div className="row wrap">
      <Tag line tone={note.basis === "atlhyper" ? "acc" : ""}>{label(c.basis, note.basis)}</Tag>
      <span className="mut">{fill(label(c.notes, note.code), params)}</span>
    </div>
  );
}

function stateText(item: ConformanceItem, c: ReturnType<typeof useConformanceText>["c"], label: ReturnType<typeof useConformanceText>["label"]) {
  const state = label(c.states, item.state);
  return item.source ? `${state} · ${label(c.source, item.source)}` : state;
}

/** 状态那一格：标签里只放状态，来源另起一行（来源的文字长，放进标签会被列宽截掉） */
function StateCell({ item }: { item: ConformanceItem }) {
  const { c, label } = useConformanceText();
  return (
    <span className="stack">
      <Pill tone={GRADE_TONE[item.grade] ?? ""}>{label(c.states, item.state)}</Pill>
      {item.source && <small className="mut2">{label(c.source, item.source)}</small>}
    </span>
  );
}

export function ServiceConformance({ namespace, name, env }: { namespace: string; name: string; env?: string }) {
  const { c } = useConformanceText();
  const { clusterId } = useCurrentCluster();
  const query = useQuery(serviceConformanceQuery(clusterId, namespace, name, env));
  useScrollToHash(CARD_ID, query.isSuccess || query.isError);
  const v = query.data;
  const say = !v ? "" : v.status !== "ok" ? fill(c.status[v.status] ?? v.status, { minutes: v.limits.intervalMinutes })
    : fill(c.summary, { present: v.summary.present, legacy: v.summary.legacy, missing: v.summary.missing, na: v.summary.notApplicable });
  if (!v && query.isError) return <Card id={CARD_ID} title={c.title} className="c12"><LoadFailed query={query} /></Card>;
  return (
    <FoldCard id={CARD_ID} title={c.title} summary={<span>{say}</span>}>
      <CardBody className="row wrap">
        {v && <CheckedAside view={v} />}
        <RecheckButton namespace={namespace} name={name} env={env} />
      </CardBody>
      <QueryBlock query={query} requireCluster>
        {(d) => (d.status === "ok" ? <ConformanceBody view={d} /> : null)}
      </QueryBlock>
    </FoldCard>
  );
}

/** 立刻重查：要能看链路（traces.read），没有时显示带锁的按钮；限频在后端，超了按错误码说 */
function RecheckButton({ namespace, name, env }: { namespace: string; name: string; env?: string }) {
  const { c } = useConformanceText();
  const can = useCan();
  const { clusterId } = useCurrentCluster();
  const recheck = useMutation(recheckConformanceMutation());
  const r = c.recheck;
  if (!can("traces.read")) return <LockedAction need="traces.read">{r.button}</LockedAction>;
  const run = () =>
    recheck.mutate(
      { clusterId, namespace, name, env },
      {
        onSuccess: () => toast(r.done),
        onError: (err) => {
          const code = viewErrorCode(err);
          const wait = code === "rate_limited" ? retryAfterSeconds(err) : null;
          toast.error(wait != null ? fill(r.retryIn, { seconds: wait }) : fill(r.failed, { reason: (code && r.reasons[code]) || code || "" }));
        },
      },
    );
  return (
    <Btn small onClick={run} disabled={recheck.isPending || clusterId === ""}>
      {recheck.isPending ? r.running : r.button}
    </Btn>
  );
}

function CheckedAside({ view }: { view: ConformanceView }) {
  const { c } = useConformanceText();
  if (!view.checkedAt) return null;
  return <span>{fill(c.checked, { time: shortDateTime(view.checkedAt, new Date()), minutes: view.window.minutes })}</span>;
}

function ConformanceBody({ view: v }: { view: ConformanceView }) {
  const { c, label } = useConformanceText();
  const rows = v.items.map((it) => ({
    key: it.key,
    cells: {
      item: (
        <span className="stack">
          <span>{label(c.keys, it.key)}</span>
          {c.keys[it.key] && it.key.includes(".") && <small className="mono mut2">{it.key}</small>}
        </span>
      ),
      state: <StateCell item={it} />,
      seen: (
        <span className="stack">
          {it.seen.length > 0 && <span className="mono">{it.seen.join(", ")}</span>}
          {it.wanted.length > 0 && <small className="mut2">{fill(c.wanted, { names: it.wanted.join(", ") })}</small>}
        </span>
      ),
      affects: (
        <span className="stack">
          {it.affects.length > 0 && <span>{it.affects.map((a) => label(c.affects, a)).join(c.sep)}</span>}
          {it.notes.map((n, i) => (
            <NoteLine key={`${n.code}-${i}`} note={n} />
          ))}
        </span>
      ),
    },
  }));
  return (
    <>
      {v.truncated && <CardBody><p className="mut">{fill(c.truncated, { limit: v.limits.keysLimit })}</p></CardBody>}
      <Table
        label={c.title}
        columns={[
          { key: "item", header: c.cols.item, width: "minmax(160px,1.2fr)", wrap: true },
          { key: "state", header: c.cols.state, width: "minmax(120px,0.8fr)", wrap: true },
          { key: "seen", header: c.cols.seen, width: "minmax(160px,1.4fr)", wrap: true },
          { key: "affects", header: c.cols.affects, width: "minmax(200px,1.6fr)", wrap: true },
        ]}
        rows={rows}
      />
      <Unrecognized view={v} />
    </>
  );
}

function Unrecognized({ view: v }: { view: ConformanceView }) {
  const { c, label } = useConformanceText();
  const u = v.unrecognized;
  const u18 = c.unrecognized;
  let body;
  if (u.hidden) body = <p className="mut"><NeedText need="traces.read" text={u18.hidden} values={{ count: u.count }} /></p>;
  else if (u.names.length === 0) body = <p className="mut">{u18.none}</p>;
  else
    body = (
      <>
        <div className="row wrap">
          {u.names.map((n) => (
            <Tag key={`${n.name}:${n.reason}`} line>
              <span className="mono">{n.name}</span> · {label(u18.reasons, n.reason)}
            </Tag>
          ))}
        </div>
        {u.truncated && <p className="mut">{fill(u18.truncated, { count: u.count, limit: v.limits.unrecognizedLimit })}</p>}
      </>
    );
  return (
    <CardBody>
      <p>
        <b>{u18.title}</b>
      </p>
      <p className="mut">{u18.hint}</p>
      {body}
    </CardBody>
  );
}

/** 运行时页签没上报时的一行：引用体检里「运行时指标」那一项（状态与说明）；体检没有结果时不显示 */
export function ConformanceRuntimeLine({ namespace, name, env }: { namespace: string; name: string; env?: string }) {
  const { c, label } = useConformanceText();
  const { clusterId } = useCurrentCluster();
  const query = useQuery(serviceConformanceQuery(clusterId, namespace, name, env));
  const item = query.data?.status === "ok" ? query.data.items.find((it) => it.key === "runtime") : undefined;
  if (!item) return null;
  return (
    <div className="stack">
      <p>{fill(c.runtime, { state: stateText(item, c, label) })}</p>
      {item.seen.length > 0 && <span className="mono">{item.seen.join(", ")}</span>}
      {item.notes.map((n, i) => (
        <NoteLine key={`${n.code}-${i}`} note={n} />
      ))}
    </div>
  );
}
