"use client";

/**
 * 环境体检（/environment）：认出了这个集群是什么样，每一样数据到没到；没到的为什么、怎么开、缺了影响什么。
 * 要处理的在最上面；正常的、这里本来就没有的各收成一行，点开看。
 * 分在哪一类、说哪一句、给哪条命令全由后端判，这里照着画；没有内容的那几类不占地方。
 */
import { useQuery } from "@tanstack/react-query";
import { useI18n } from "@/i18n/context";
import { useCurrentCluster } from "@/hooks/useCurrentCluster";
import { environmentCheckQuery } from "@/queries/environment";
import type { EnvironmentCheck } from "@/types/environment";
import { useEnvironmentText } from "@/ui/environment/useEnvironmentText";
import { fill } from "@/ui/format/template";
import { ago } from "@/ui/format/time";
import { useNow } from "@/ui/hooks/useNow";
import { Btn, Tag } from "@/ui/primitives/basic";
import { Card, PageHeader } from "@/ui/primitives/layout";
import { useCrumbs } from "@/ui/shell/crumbs";
import { QueryBlock } from "@/ui/states/QueryBlock";
import { FoldedRows, ItemsCard, RowsCard } from "./_parts/Sections";

export default function EnvironmentPage() {
  const { t } = useI18n();
  const e = t.ui.environment;
  useCrumbs([{ label: e.title }]);
  const { say } = useEnvironmentText();
  const { clusterId } = useCurrentCluster();
  const query = useQuery(environmentCheckQuery(clusterId));
  const check = query.data;
  return (
    <main className="content wide">
      <PageHeader
        className="c12"
        title={fill(e.titleOf, { cluster: clusterId })}
        desc={check ? say(check.summary) : ""}
        actions={<Btn small disabled={query.isFetching} onClick={() => void query.refetch()}>{e.recheck}</Btn>}
      />
      {check ? <Sections check={check} clusterId={clusterId} /> : <Card className="c12"><QueryBlock query={query} requireCluster>{() => null}</QueryBlock></Card>}
    </main>
  );
}

function Sections({ check, clusterId }: { check: EnvironmentCheck; clusterId: string }) {
  const { t } = useI18n();
  const e = t.ui.environment;
  const { say } = useEnvironmentText();
  const now = useNow(10_000);
  const { todo, attention, fine, absent, unknown } = check;
  return (
    <>
      {check.tags.length > 0 && <div className="chips env-tags c12">{check.tags.map((tag) => <Tag key={tag.code}>{say(tag)}</Tag>)}</div>}
      {todo.length > 0 && <ItemsCard title={e.sections.todo} aside={fill(e.todoCount, { n: todo.length })} items={todo} clusterId={clusterId} />}
      {attention.length > 0 && <ItemsCard title={e.sections.attention} aside={fill(e.attentionCount, { n: attention.length })} items={attention} clusterId={clusterId} />}
      {unknown.length > 0 && <RowsCard title={e.sections.unknown} rows={unknown} />}
      {fine.length > 0 && <FoldedRows id="fine" title={fill(e.fineCount, { n: fine.length })} rows={fine} note={check.checkedAt ? fill(e.checkedAt, { time: ago(check.checkedAt, now, t.ui.time.ago) }) : undefined} />}
      {absent.length > 0 && <FoldedRows id="absent" title={fill(e.absentCount, { n: absent.length })} rows={absent} />}
    </>
  );
}
