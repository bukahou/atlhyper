"use client";

/**
 * 平时主卡下面那一张：不急，但值得看一眼的几件。列哪几件、先后都由后端定；
 * 没有时写没有，没取到、数据不是现在的时各写各的，不当成没有。
 */
import { ServiceName } from "@/ui/identity/ServiceName";
import type { UseQueryResult } from "@tanstack/react-query";
import type { OverviewBrief } from "@/api/insight";
import { useI18n } from "@/i18n/context";
import { useConnectionStore } from "@/store/connectionStore";
import { fill } from "@/ui/format/template";
import { objectHref } from "@/ui/incidents/links";
import { usePhraseText } from "@/ui/insight/usePhraseText";
import { paths } from "@/ui/paths";
import { Dot, UiLink } from "@/ui/primitives/basic";
import { Card } from "@/ui/primitives/layout";
import { Empty } from "@/ui/primitives/layout";
import { LoadFailed } from "@/ui/states/LoadFailed";
import { QueryBlock } from "@/ui/states/QueryBlock";
import { namespaceText } from "@/ui/services/outside";

type Watch = NonNullable<OverviewBrief["calm"]>["watch"];
type Item = Watch["items"][number];

const keyOf = (x: Item) => x.host || `${x.type}/${x.namespace}/${x.name}`;

/** 服务到服务详情，工作负载到资源页，其余同事件成员的去处；没有页面的只写名字 */
function Subject({ item: x }: { item: Item }) {
  const { t } = useI18n();
  const href = x.type === "service" && x.namespace ? paths.service(x.namespace, x.name) : objectHref(x.type, x.namespace, x.name, x.host);
  if (x.type === "service") return href ? <UiLink href={href}><ServiceName name={x.name} namespace={x.namespace} withEnv small /></UiLink> : <ServiceName name={x.name} namespace={x.namespace} withEnv small />;
  const label = x.host || (x.namespace && x.type !== "node" ? `${namespaceText(x.namespace, t.ui.services)}/${x.name}` : x.name);
  return href ? <UiLink href={href}>{label}</UiLink> : <span>{label}</span>;
}

export function WatchCard({ query }: { query: UseQueryResult<OverviewBrief> }) {
  const { t } = useI18n();
  const h = t.ui.home.watch;
  const text = usePhraseText();
  const cut = useConnectionStore((st) => st.down) || query.isError;
  const w = query.data?.calm?.watch;
  const n = w ? w.items.length + w.more : 0;
  return (
    <Card title={h.title} aside={n > 0 ? fill(h.count, { n }) : undefined} className="c6 g-list g-watch">
      <QueryBlock query={query} requireCluster isEmpty={() => false} empty={h.none}>
        {() => w && (
          <>
            {w.items.map((x) => (
              <div key={keyOf(x)} className="g-li">
                <Dot tone="warn" />
                <div>
                  <b><Subject item={x} /></b>
                  <small>{x.notes.map(text).join(" · ")}</small>
                </div>
              </div>
            ))}
            {w.more > 0 && <p className="g-li mut2">{fill(h.more, { n: w.more })}</p>}
            {w.missing.length > 0 && <p className="g-li"><LoadFailed query={query} line what={fill(h.missing, { parts: w.missing.map((x) => h.parts[x]).join(t.ui.join.list) })} /></p>}
            {(cut || w.outdated) && <p className="g-li mut2">{h.outdated}</p>}
            {n === 0 && w.missing.length === 0 && !cut && !w.outdated && <Empty>{h.none}</Empty>}
          </>
        )}
      </QueryBlock>
    </Card>
  );
}
