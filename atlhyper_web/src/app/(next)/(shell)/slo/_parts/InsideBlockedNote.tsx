"use client";

/** 从集群里面连不上、说不出外面打不打得开的入口（后端判的）：请人从外面打开试一次；能改探测的人点一下就记下，以后不再报 */
import { useMutation } from "@tanstack/react-query";
import { useI18n } from "@/i18n/context";
import { useCan } from "@/hooks/useCan";
import { useCurrentCluster } from "@/hooks/useCurrentCluster";
import { confirmProbeOutsideMutation } from "@/queries/probes";
import { fill } from "@/ui/format/template";
import { Btn, Tag } from "@/ui/primitives/basic";
import { Icon } from "@/ui/primitives/icons";

export function InsideBlockedNote({ hosts }: { hosts: string[] }) {
  const { t } = useI18n();
  const x = t.ui.slo.probes.inside;
  const can = useCan();
  const { clusterId } = useCurrentCluster();
  const confirm = useMutation(confirmProbeOutsideMutation());
  if (hosts.length === 0) return null; // 一个都没有时没什么要说的（不是「没有数据」）
  return (
    <div style={{ margin: "0 16px 10px" }}>
      <p className="mnote">
        <Icon name="info" />
        <span>{fill(x.note, { n: hosts.length })}</span>
      </p>
      <div className="chips" style={{ marginTop: 6 }}>
        {hosts.map((host) =>
          can("slo.manage") ? (
            <Btn key={host} small disabled={confirm.isPending} onClick={() => confirm.mutate({ host, clusterId, reachable: true })}>
              {fill(x.confirm, { host })}
            </Btn>
          ) : (
            <Tag key={host}>{host}</Tag>
          ),
        )}
      </div>
      {confirm.isError && <p className="hot">{x.failed}</p>}
    </div>
  );
}
