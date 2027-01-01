"use client";

/**
 * 链路页最上面：标题与搜索框一行，下面是能点的条数（全部、只看失败的、只看慢的）与各服务（占用时间多的在前，放不下的收进下拉）。
 */
import { useRouter } from "next/navigation";
import type { TraceOperations } from "@/api/observe-apm";
import { useI18n } from "@/i18n/context";
import { traceIdIn, type OperationFilter } from "@/lib/traces/operations";
import { grouped } from "@/lib/format/number";
import { fill } from "@/lib/format/template";
import { ServiceName } from "@/ui/identity/ServiceName";
import { paths } from "@/lib/paths";
import { Btn, Chip } from "@/ui/primitives/basic";
import { Icon } from "@/ui/primitives/icons";

export function TraceSearch({ text, onText }: { text: string; onText: (v: string) => void }) {
  const s = useI18n().t.ui.traces;
  const router = useRouter();
  const id = traceIdIn(text);
  return (
    <div className="c12 log-head">
      <h1>{s.title}</h1>
      <label className="ask-box">
        <Icon name="search" />
        <input type="text" value={text} onChange={(e) => onText(e.target.value)} onKeyDown={(e) => e.key === "Enter" && id && router.push(paths.trace(id))} placeholder={s.search} aria-label={s.search} autoComplete="off" />
        {id && <Btn small href={paths.trace(id)}>{s.openTrace}</Btn>}
      </label>
      <p className="op-desc">{s.desc}</p>
    </div>
  );
}

/** 一排最多直接列几个服务，多的收进下拉 */
const SHOWN = 6;
const refOf = (x: { name: string; namespace: string }) => JSON.stringify([x.name, x.namespace]);

interface TraceFiltersProps {
  data: TraceOperations | undefined;
  only: OperationFilter["only"];
  onOnly: (v: OperationFilter["only"]) => void;
  service: string;
  namespace: string;
  onService: (name: string, namespace: string) => void;
}

export function TraceFilters({ data, only, onOnly, service, namespace, onService }: TraceFiltersProps) {
  const s = useI18n().t.ui.traces;
  const services = data?.services ?? [];
  const isPicked = (x: { name: string; namespace: string }) => x.name === service && (!namespace || !x.namespace || x.namespace === namespace);
  // 正筛着的一定列出来（这段时间没有它的请求时也点得掉）
  const picked = service ? (services.find(isPicked) ?? { name: service, namespace }) : undefined;
  const front = services.slice(0, SHOWN);
  const listed = picked && !front.some(isPicked) ? [...front, picked] : front;
  const rest = services.filter((x) => !listed.some((y) => refOf(y) === refOf(x)));
  const count = { "": data?.total, failed: data?.failed, slow: data?.slow };
  return (
    <div className="c12 op-filters">
      <div className="chips" role="group" aria-label={s.only.label}>
        {(["", "failed", "slow"] as const).map((k) => (
          <Chip key={k} on={only === k} disabled={k !== "" && only !== k && !count[k]} title={k === "slow" ? s.only.slowHint : undefined} onClick={() => onOnly(only === k ? "" : k)}>
            {s.only[k || "all"]}
            {count[k] !== undefined && <b>{grouped(count[k])}</b>}
          </Chip>
        ))}
      </div>
      <div className="chips" role="group" aria-label={s.service.label}>
        {listed.map((x) => {
          const on = isPicked(x);
          return (
            <Chip key={refOf(x)} on={on} onClick={() => (on ? onService("", "") : onService(x.name, x.namespace))}>
              <ServiceName name={x.name} namespace={x.namespace} small />
              {on && "✕"}
            </Chip>
          );
        })}
        {rest.length > 0 && (
          <select
            className="chip"
            aria-label={s.service.label}
            value=""
            onChange={(e) => {
              const x = rest.find((r) => refOf(r) === e.target.value);
              if (x) onService(x.name, x.namespace);
            }}
          >
            <option value="">{fill(s.service.more, { n: rest.length })}</option>
            {rest.map((x) => <option key={refOf(x)} value={refOf(x)}>{x.name}</option>)}
          </select>
        )}
      </div>
    </div>
  );
}
