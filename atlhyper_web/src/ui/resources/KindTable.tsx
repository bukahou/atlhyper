"use client";

/**
 * 一类 K8s 资源的清单，各类同一套：不正常的在前（后端排好），名字前带状态点（只有不正常的上色），认得出是哪个服务的带它的图标。
 * 手机上一行分几行写，每个值前面写上列名；按名字筛、只看不正常的（对已加载的数据即时筛）。
 * 点一行打开详情抽屉：打开的是谁记在地址的 open 参数里（namespace/name），别处可以直接链过来；浏览器「后退」关掉抽屉。
 * 每一类的列与取值在 lists/ 里定义。
 * 这一类这一轮没采到时按后端给的 collection 说（沿用上次 / 没采到），⛔ 不把没采到说成「没有」。
 */
import { useCallback, useState, type ReactNode } from "react";
import { useRouter, useSearchParams } from "next/navigation";
import type { UseQueryResult } from "@tanstack/react-query";
import { useI18n } from "@/i18n/context";
import { fill } from "@/ui/format/template";
import { ServiceTile } from "@/ui/identity/Tile";
import { useIdentity } from "@/ui/identity/useIdentity";
import { Btn, Dot, type Tone } from "@/ui/primitives/basic";
import { Card } from "@/ui/primitives/layout";
import { Table, type Column } from "@/ui/primitives/table";
import { QueryBlock } from "@/ui/states/QueryBlock";
import { CollectedBody, collectionEmpty, useCollectionView } from "@/ui/states/Collection";
import type { ListCollection } from "@/api/list-collection";
import { useCommandSettle } from "@/hooks/useCommandSettle";
import { changeKeys } from "@/queries/keys-ui";
import { clusterKeys, type ClusterResourceKind } from "@/queries/keys";
import { parseResourceRef, paths } from "@/ui/paths";
import { ResourceDrawer, type DrawerTarget } from "./ResourceDrawer";
import { KIND_PAGE, pageOf } from "./paging";

export interface KindRow {
  key: string;
  /** 显示与按名字筛用的名字 */
  name: string;
  tone: Tone;
  cells: Record<string, ReactNode>;
  /** 这一行对应的 K8s 对象（集群级的 namespace 为空）；没有的行点不开 */
  ref?: { namespace: string; name: string };
  /** 这一行是跑着某个服务的工作负载：清单里有这个服务时，名字前面带它的图标 */
  service?: boolean;
  /** 点不开的行（如 K8s 事件）按命名空间筛时用它 */
  namespace?: string;
}


export interface KindFilter {
  text: string;
  abnormal: boolean;
  /** 空串 = 全部命名空间 */
  namespace: string;
}

/** 有写操作的类型 → 它的列表与详情的键前缀（类型名与旧查询键的写法不同的，在这里对上） */
const SETTLE_SCOPE: Partial<Record<string, ClusterResourceKind>> = { deployment: "deployment", pod: "pod" };

export const toneOf = (tone: string | undefined): Tone => (tone === "warn" || tone === "crit" || tone === "ok" ? tone : "");

export function KindTable<T>({ kind, title, query, columns, toRow, filter, total, empty }: { kind: string; title: string; /** 列表与这一类这一轮的采集情况（各类列表同一个形状） */ query: UseQueryResult<{ items: T[]; collection?: ListCollection }>; columns: Column[]; toRow: (item: T) => KindRow; filter: KindFilter; /** 后端只给了一页时，分页前的总数 */ total?: number; /** 没有数据时的说法（默认「暂无」） */ empty?: ReactNode }) {
  const { t } = useI18n();
  const s = t.ui.resources;
  const router = useRouter();
  const open = parseResourceRef(useSearchParams().get("open"));
  // 打开抽屉记一条历史（浏览器「后退」就关掉）；关掉时替换当前这条，不再多出一步
  const openDrawer = useCallback((ref: { namespace: string; name: string }) => router.push(paths.resources(kind, ref), { scroll: false }), [router, kind]);
  const closeDrawer = useCallback(() => router.replace(paths.resources(kind), { scroll: false }), [router, kind]);
  // 等指令到终态再刷新：放在清单这一层，关掉弹窗和抽屉也照样等
  const settle = useCommandSettle();
  const onCommand = (commandId: string) => {
    const scope = SETTLE_SCOPE[kind];
    void settle(commandId, [...(scope ? clusterKeys.resourceScope(scope) : []), changeKeys.all]);
  };
  const view = useCollectionView(query.data?.collection);
  const all = (query.data?.items ?? []).map(toRow);
  const text = filter.text.trim().toLowerCase();
  const shown = all.filter(
    (r) =>
      (!text || r.name.toLowerCase().includes(text)) &&
      (!filter.abnormal || r.tone === "warn" || r.tone === "crit") &&
      (!filter.namespace || (r.ref?.namespace ?? r.namespace) === filter.namespace),
  );
  // 一次显示一页；换类型或筛选条件时回到第一页
  const pageKey = `${kind}|${text}|${filter.abnormal}|${filter.namespace}`;
  const [paging, setPaging] = useState({ key: pageKey, limit: KIND_PAGE });
  const limit = paging.key === pageKey ? paging.limit : KIND_PAGE;
  const page = pageOf(shown, limit);
  const aside = !query.data
    ? ""
    : shown.length !== all.length
      ? fill(s.shown, { count: all.length, shown: shown.length })
      : total !== undefined && total > all.length
        ? fill(s.latest, { total, count: all.length })
        : fill(s.total, { count: all.length });
  return (
    <Card title={title} aside={<span>{aside}</span>} className="c12 kind-list">
      {/* 整份快照旧了也在 collection 里（agent_silent），不再另挂 K8s 新鲜度，免得同一件事说两遍 */}
      <QueryBlock query={query} requireCluster isEmpty={(d) => d.items.length === 0} empty={collectionEmpty(view, empty ?? s.empty, t.ui.states.collection.emptyWithNote)}>
        {() => (
          <CollectedBody view={view}>
            {shown.length === 0 ? (
              <div className="empty">{s.noMatch}</div>
            ) : (
              <Table
                label={title}
                dense
                columns={columns}
                rows={page.rows.map((r) => ({
                  key: r.key,
                  onClick: r.ref ? () => openDrawer(r.ref!) : undefined,
                  cells: {
                    ...Object.fromEntries(columns.map((c) => [c.key, <CellWithLabel key={c.key} label={c.header}>{r.cells[c.key]}</CellWithLabel>])),
                    name: (
                      <span className="nm">
                        <Dot tone={r.tone === "ok" ? "" : r.tone} />
                        {r.service && <OwnTile row={r} />}
                        <b title={r.name}>{r.name}</b>
                      </span>
                    ),
                  },
                }))}
              />
            )}
          </CollectedBody>
        )}
      </QueryBlock>
      {shown.length > KIND_PAGE && (
        <div className="card-ft">
          <span>{fill(s.pageShown, { n: page.rows.length, total: shown.length })}</span>
          {page.next > 0 && (
            <Btn small onClick={() => setPaging({ key: pageKey, limit: limit + KIND_PAGE })}>
              {fill(s.pageMore, { n: page.next })}
            </Btn>
          )}
        </div>
      )}
      {open && <OpenDrawer target={{ kind, ...open }} rows={all} columns={columns} loaded={query.data !== undefined} onCommand={onCommand} onClose={closeDrawer} />}
    </Card>
  );
}

/** 列名平时不出（表头写着），手机上没有表头时写在值前面 */
function CellWithLabel({ label, children }: { label: ReactNode; children: ReactNode }) {
  return <>{label && <i className="kl">{label}</i>}{children}</>;
}

function OwnTile({ row }: { row: KindRow }) {
  const of = useIdentity()({ name: row.name, namespace: row.ref?.namespace });
  return of.known ? <ServiceTile of={of} small /> : null;
}

/** 基本信息就是清单里这一行的各列（表头 → 单元格）；表头为空的那列（状态）放到名字旁边 */
function OpenDrawer({ target, rows, columns, loaded, onCommand, onClose }: { target: DrawerTarget; rows: KindRow[]; columns: Column[]; loaded: boolean; onCommand: (commandId: string) => void; onClose: () => void }) {
  const row = rows.find((r) => r.ref && r.ref.namespace === target.namespace && r.ref.name === target.name);
  const basics: [string, ReactNode][] | null = row
    ? columns.filter((c) => c.key !== "name" && c.header && row.cells[c.key] !== undefined).map((c) => [String(c.header), row.cells[c.key]])
    : null;
  const statusCol = columns.find((c) => !c.header && c.key !== "name");
  return <ResourceDrawer target={target} status={row && statusCol ? row.cells[statusCol.key] : undefined} basics={loaded ? basics : []} onCommand={onCommand} onClose={onClose} />;
}
