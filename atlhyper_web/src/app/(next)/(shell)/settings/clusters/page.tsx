"use client";

/**
 * 设置 · 集群：集群卡片（状态、Agent 版本与最近上报、接入令牌的前缀与签发时间）、外面的机器、入口路径、怎么接入一个新集群。
 * 需要 clusters.manage；没有时整页演示数据 + 横幅。令牌不到期（总纲待定 7），卡片显示签发时间。
 */
import { useState } from "react";
import { useMutation, useQuery } from "@tanstack/react-query";
import { toast } from "sonner";
import type { ClusterRegistryItem } from "@/api/cluster-registry";
import { useI18n } from "@/i18n/context";
import { clusterRegistryQuery, issueClusterTokenMutation, unregisterClusterMutation } from "@/queries/cluster-registry";
import { environmentClustersQuery } from "@/queries/environment";
import { clusterWriteFailure } from "@/lib/cluster-registry-input";
import { notFetched } from "@/lib/view-error";
import { MOCK_CLUSTER_REGISTRY } from "@/mock/cluster-registry";
import { fill } from "@/lib/format/template";
import { Btn } from "@/ui/primitives/basic";
import { FoldCard } from "@/ui/primitives/FoldCard";
import { ConfirmModal } from "@/ui/overlays/ConfirmModal";
import { TokenOnceModal } from "@/ui/overlays/TokenOnceModal";
import { LoadFailed } from "@/ui/states/LoadFailed";
import { QueryBlock } from "@/ui/states/QueryBlock";
import { LockedAction } from "@/ui/states/Locked";
import { SettingsFrame, useSettingsMode } from "@/ui/settings/SettingsFrame";
import { ClusterCards } from "./_parts/ClusterCards";
import { ClusterModal } from "./_parts/ClusterModal";
import { EntryPathSection } from "./_parts/EntryPathSection";
import { MachinesSection } from "./_parts/MachinesSection";

type Dialog =
  | { kind: "register"; cluster: ClusterRegistryItem | null }
  | { kind: "edit"; cluster: ClusterRegistryItem }
  | { kind: "rotate"; cluster: ClusterRegistryItem }
  | { kind: "remove"; cluster: ClusterRegistryItem }
  | { kind: "token"; clusterId: string; token: string };

export default function ClustersPage() {
  const { t } = useI18n();
  const c = t.ui.clusters;
  const r = t.clusterRegistry;
  const mode = useSettingsMode("clusters");
  const real = mode === "real";
  const registry = useQuery(clusterRegistryQuery(real));
  const checks = useQuery(environmentClustersQuery(real));
  const issue = useMutation(issueClusterTokenMutation());
  const unregister = useMutation(unregisterClusterMutation());
  const [dialog, setDialog] = useState<Dialog | null>(null);
  const close = () => setDialog(null);
  const fail = (e: unknown) => toast(`${t.ui.common.failedPrefix}${r.errors[clusterWriteFailure(e)]}`);
  const showToken = (clusterId: string, token: string) => setDialog({ kind: "token", clusterId, token });
  const issueFor = (cl: ClusterRegistryItem) => issue.mutate({ clusterId: cl.clusterId, deliverToken: (token) => showToken(cl.clusterId, token) }, { onError: fail });

  const actions = real ? (
    <Btn variant="primary" small icon="plus" onClick={() => setDialog({ kind: "register", cluster: null })}>{c.register}</Btn>
  ) : (
    <LockedAction need="clusters.manage">{c.register}</LockedAction>
  );
  const cards = (list: ClusterRegistryItem[]) =>
    list.length === 0 ? (
      <section className="card"><div className="empty">{c.empty}</div></section>
    ) : (
      <ClusterCards
        clusters={list}
        real={real}
        checks={checks.data ?? []}
        onRegister={(cl) => setDialog({ kind: "register", cluster: cl })}
        onToken={(cl) => (cl.tokenIssued ? setDialog({ kind: "rotate", cluster: cl }) : issueFor(cl))}
        onEdit={(cl) => setDialog({ kind: "edit", cluster: cl })}
        onRemove={(cl) => setDialog({ kind: "remove", cluster: cl })}
      />
    );
  return (
    <SettingsFrame section="clusters" mode={mode} actions={actions}>
      {/* 一次取回所有集群的体检：没取到时在清单上面说一次，不在每张卡片上重复 */}
      {notFetched(checks) && <p className="sm mut2"><LoadFailed query={checks} line what={t.ui.states.notFetched.checks} /></p>}
      {real ? <QueryBlock query={registry}>{cards}</QueryBlock> : cards(MOCK_CLUSTER_REGISTRY)}
      <MachinesSection clusters={real ? (registry.data ?? []) : MOCK_CLUSTER_REGISTRY} real={real} />
      {/* 入口路径：选中的集群从外面进来经过哪些组件（自动推的 + 声明的） */}
      <EntryPathSection clusters={real ? (registry.data ?? []) : MOCK_CLUSTER_REGISTRY} real={real} />
      {/* 接过一次之后很少再看：平时收成一行，一个集群都没有时开着 */}
      <FoldCard title={c.howto} open={real && registry.data?.length === 0}>
        <div className="card-bd">
          <ol className="howto">
            {c.steps.map((s) => (
              <li key={s.title}>
                <b>{s.title}</b>
                <span>{s.body}</span>
              </li>
            ))}
          </ol>
        </div>
      </FoldCard>

      {(dialog?.kind === "register" || dialog?.kind === "edit") && (
        <ClusterModal mode={dialog.kind} cluster={dialog.cluster} onClose={close} onToken={showToken} />
      )}
      {dialog?.kind === "rotate" && (
        <ConfirmModal
          title={r.rotateConfirmTitle}
          confirm={c.rotate}
          pending={issue.isPending}
          onClose={close}
          onConfirm={() => issueFor(dialog.cluster)}
        >
          <p className="sm mut">{fill(r.rotateConfirmMessage, { name: dialog.cluster.name || dialog.cluster.clusterId })}</p>
        </ConfirmModal>
      )}
      {dialog?.kind === "remove" && (
        <ConfirmModal
          danger
          title={r.unregisterConfirmTitle}
          confirm={c.remove}
          pending={unregister.isPending}
          onClose={close}
          onConfirm={() => unregister.mutate(dialog.cluster.clusterId, { onSuccess: () => { toast(r.unregisteredToast); close(); }, onError: fail })}
        >
          <p className="sm mut">{fill(r.unregisterConfirmMessage, { name: dialog.cluster.name || dialog.cluster.clusterId })}</p>
        </ConfirmModal>
      )}
      {dialog?.kind === "token" && (
        <TokenOnceModal
          title={c.tokenTitle}
          subject={<>{r.tokenFor + t.ui.join.colon}<span className="mono">{dialog.clusterId}</span></>}
          token={dialog.token}
          usage={r.tokenUsageHint}
          onClose={close}
        />
      )}
    </SettingsFrame>
  );
}
