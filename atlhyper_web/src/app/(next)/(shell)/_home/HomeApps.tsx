"use client";

/** 总览上的应用：一个应用在一组环境里一行，有问题的在前（先后、数、好不好都由后端给）。几个服务的点进依赖图那个环境，只有一个的直接进它 */
import { useQuery } from "@tanstack/react-query";
import type { HomeApp } from "@/api/overview";
import { useI18n } from "@/i18n/context";
import { homeAppsQuery } from "@/queries/overview";
import { msText, rpsText } from "@/ui/format/number";
import { fill } from "@/ui/format/template";
import { windowText } from "@/ui/format/window";
import { EnvGroupTag } from "@/ui/identity/EnvGroupTag";
import { useIdentityTitle } from "@/ui/identity/ServiceName";
import { ServiceTile } from "@/ui/identity/Tile";
import { useIdentity } from "@/ui/identity/useIdentity";
import { paths } from "@/ui/paths";
import { Dot, UiLink } from "@/ui/primitives/basic";
import { Card } from "@/ui/primitives/layout";
import { Table } from "@/ui/primitives/table";
import { QueryBlock } from "@/ui/states/QueryBlock";

/** 一行里最多画几个图标；再多时少画两个，给后面的个数留地方，不换行 */
const TILES = 8;
const TILES_WITH_COUNT = TILES - 2;

const hrefOf = (a: HomeApp) => {
  const [only, more] = a.services;
  return only && !more ? paths.service(only.namespace, only.name, undefined, only.environment) : paths.serviceMap(a.envGroup);
};

export function HomeApps({ clusterId, className }: { clusterId: string; className: string }) {
  const { t } = useI18n();
  const h = t.ui.home.apps;
  const units = t.ui.services.units;
  const query = useQuery(homeAppsQuery(clusterId));
  const win = query.data ? windowText(query.data.window, t.ui.home.win) : "";
  return (
    <Card title={h.title} aside={<UiLink href={paths.serviceMap()}>{h.all}</UiLink>} className={className}>
      <QueryBlock signal="traces" query={query} requireCluster isEmpty={(d) => d.apps.length === 0} empty={fill(h.empty, { window: win })}>
        {(d) => (
          <Table
            label={h.title}
            dense
            columns={[
              { key: "app", header: h.app, width: "minmax(110px,1fr)" },
              { key: "services", header: h.services, width: "minmax(110px,1.7fr)" },
              { key: "rps", header: h.rps, width: "76px", align: "right" },
              { key: "p95", header: "P95", width: "84px", align: "right" },
              { key: "status", header: h.status, width: "minmax(96px,.9fr)" },
            ]}
            rows={d.apps.map((a) => ({
              key: `${a.app}@${a.envGroup}@${a.outside}`,
              href: hrefOf(a),
              cells: {
                app: <span className="home-app"><b>{a.app || h.unnamed}</b><EnvGroupTag group={a.envGroup} /></span>,
                services: <Tiles app={a} />,
                rps: <span className="num" title={fill(h.counted, { names: a.entries.join(t.ui.join.list), window: win })}>{rpsText(a.rps, units.perSec)}</span>,
                p95: <span className="num">{msText(a.p95Ms, units)}</span>,
                status: <Health app={a} />,
              },
            }))}
          />
        )}
      </QueryBlock>
    </Card>
  );
}

function Tiles({ app: a }: { app: HomeApp }) {
  const identify = useIdentity();
  const title = useIdentityTitle();
  // 出问题的一定画出来；放得下时照后端给的先后
  const bad = (x: HomeApp["services"][number]) => x.status.tone === "crit" || x.status.tone === "warn";
  const shown = a.services.length <= TILES ? a.services : [...a.services.filter(bad), ...a.services.filter((x) => !bad(x))].slice(0, TILES_WITH_COUNT);
  return (
    <span className="home-tiles">
      {shown.map((x) => {
        const of = identify(x);
        return <span key={`${x.namespace}/${x.name}@${x.environment}`} className={bad(x) ? x.status.tone : undefined} title={title(of)}><ServiceTile of={of} small /></span>;
      })}
      {a.services.length > shown.length && <small>+{a.services.length - shown.length}</small>}
    </span>
  );
}

function Health({ app: a }: { app: HomeApp }) {
  const { t } = useI18n();
  const h = t.ui.home.apps;
  const identify = useIdentity();
  const bad = a.services.filter((x) => x.status.tone === "crit" || x.status.tone === "warn");
  const text = a.troubled === 1 && bad[0] ? fill(h.one, { name: identify(bad[0]).short }) : a.troubled > 0 ? fill(h.troubled, { n: a.troubled }) : a.tone === "unknown" ? h.unknown : h.fine;
  return (
    <span className={`home-st ${a.tone}`} title={a.unknown > 0 && a.tone !== "unknown" ? fill(h.unsure, { n: a.unknown }) : undefined}>
      <Dot tone={a.tone === "unknown" ? "" : a.tone} />
      {text}
    </span>
  );
}
