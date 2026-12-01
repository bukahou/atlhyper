"use client";

/**
 * 节点详情的标题：名称、状态、角色、大小；右侧封锁 / 解除封锁、看日志、问 AtlHyper。
 */
import type { NodeDetail } from "@/types/node-metrics";
import { useI18n } from "@/i18n/context";
import { useCan } from "@/hooks/useCan";
import { formatBytes } from "@/lib/format";
import { fill } from "@/ui/format/template";
import { useLoginHref } from "@/ui/hooks/useLoginHref";
import { Btn, Pill, Tag, type Tone } from "@/ui/primitives/basic";
import { PageHeader } from "@/ui/primitives/layout";
import { paths } from "@/ui/paths";
import { NodeScheduleAction } from "@/ui/resources/ops/NodeOps";

export function NodeHeader({ name, detail }: { name: string; detail?: NodeDetail }) {
  const { t } = useI18n();
  const s = t.ui.infra;
  const can = useCan();
  const loginHref = useLoginHref();
  const status = detail?.node.status;
  const tone: Tone = status?.tone === "warn" || status?.tone === "crit" || status?.tone === "ok" ? status.tone : "";
  const title = (
    <span className="row wrap">
      <span className="mono">{name}</span>
      {status && <Pill tone={tone}>{s.nodes.status[status.code] ?? status.code}</Pill>}
      {detail?.node.role && <Tag line>{s.nodes.roles[detail.node.role] ?? detail.node.role}</Tag>}
      {detail && detail.system.cpuCores > 0 && (
        <Tag line>{fill(s.node.size, { cores: detail.system.cpuCores, memory: formatBytes(detail.system.memoryBytes, 0) })}</Tag>
      )}
    </span>
  );
  return (
    <PageHeader
      className="c12"
      title={title}
      actions={
        <span className="row wrap">
          {detail && <NodeScheduleAction node={name} schedulable={detail.system.schedulable} />}
          <Btn small icon="logs" href={paths.logs()}>{s.node.logs}</Btn>
          <Btn small icon="spark" href={can("ai.chat") ? paths.ask() : loginHref}>{s.node.ask}</Btn>
        </span>
      }
    />
  );
}
