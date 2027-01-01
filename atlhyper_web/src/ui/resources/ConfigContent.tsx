"use client";

/**
 * ConfigMap / Secret 抽屉里的「内容」：ConfigMap 要 secret.read，Secret 要 secret.content.read；点「显示」才经指令通道现场读取（会记进审计），
 * 不进缓存（查询的 gcTime 为 0），关掉抽屉就丢掉。里面是 AtlHyper 自己的凭据的，谁都不给看，写明原因（后端随详情给 contentWithheld）。
 */
import { useState } from "react";
import { useQuery, type UseQueryResult } from "@tanstack/react-query";
import { useI18n } from "@/i18n/context";
import { useCan } from "@/hooks/useCan";
import { useCurrentCluster } from "@/hooks/useCurrentCluster";
import { configMapDataQuery, secretDataQuery } from "@/queries/cluster-content";
import type { NamespacedTarget } from "@/queries/keys";
import { resourceDetailQuery } from "@/queries/resource-detail";
import { fill } from "@/lib/format/template";
import { Btn } from "@/ui/primitives/basic";
import { Icon } from "@/ui/primitives/icons";
import { Note } from "@/ui/primitives/layout";
import { Locked } from "@/ui/states/Locked";
import { opsFailure } from "./ops/ops-text";

export function ConfigContent({ kind, target }: { kind: "configmap" | "secret"; target: NamespacedTarget }) {
  const { t } = useI18n();
  const s = t.ui.resources.drawer;
  const can = useCan();
  const need = kind === "secret" ? "secret.content.read" : "secret.read";
  const [shown, setShown] = useState(false);
  const { clusterId } = useCurrentCluster();
  const withheld = useQuery(resourceDetailQuery(clusterId, kind, target)).data?.item.contentWithheld;
  return (
    <div>
      <h2>{s.content}</h2>
      {withheld ? (
        <p className="sm mut2">
          <Icon name="lock" /> {t.ui.credentials.own.content}
        </p>
      ) : !can(need) ? (
        <Locked need={need} />
      ) : shown ? (
        <ContentView kind={kind} target={target} />
      ) : (
        <Btn small icon="lock" onClick={() => setShown(true)}>
          {s.reveal}
        </Btn>
      )}
    </div>
  );
}

function ContentView({ kind, target }: { kind: "configmap" | "secret"; target: NamespacedTarget }) {
  return kind === "secret" ? <SecretContent target={target} /> : <ConfigMapContent target={target} />;
}

function SecretContent({ target }: { target: NamespacedTarget }) {
  const { clusterId } = useCurrentCluster();
  return <ContentBody query={useQuery(secretDataQuery(clusterId, target))} />;
}

function ConfigMapContent({ target }: { target: NamespacedTarget }) {
  const { clusterId } = useCurrentCluster();
  return <ContentBody query={useQuery(configMapDataQuery(clusterId, target))} />;
}

function ContentBody({ query }: { query: UseQueryResult<Record<string, string>> }) {
  const { t } = useI18n();
  const s = t.ui.resources.drawer;
  if (query.isPending) return <p className="sm mut2">{s.contentLoading}</p>;
  if (query.isError) return <Note tone="crit">{fill(s.contentFailed, { reason: t.ui.ops.failed[opsFailure(query.error)] })}</Note>;
  const entries = Object.entries(query.data).sort(([a], [b]) => a.localeCompare(b));
  return (
    <>
      {entries.length === 0 ? (
        <p className="sm mut2">{s.contentEmpty}</p>
      ) : (
        <dl className="kv">
          {entries.map(([k, v]) => (
            <div key={k} style={{ display: "contents" }}>
              <dt className="mono">{k}</dt>
              <dd>
                <div className="codeblk wrapblk">{v}</div>
              </dd>
            </div>
          ))}
        </dl>
      )}
      <p className="sm mut2">{s.contentNote}</p>
    </>
  );
}
