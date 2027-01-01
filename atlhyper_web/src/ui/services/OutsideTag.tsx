"use client";

/** 这个服务跑在外面的哪几台机器上，每台点得进去；集群里的服务不显示 */
import type { ServiceRow } from "@/api/observe-services";
import { useI18n } from "@/i18n/context";
import { paths } from "@/lib/paths";
import { Tag, UiLink } from "@/ui/primitives/basic";

export function OutsideTag({ outside, plain }: { outside: ServiceRow["outside"]; /** 整行已经是链接时只写字 */ plain?: boolean }) {
  const { t } = useI18n();
  const s = t.ui.services.outside;
  if (!outside) return null;
  if (outside.machines.length === 0) return <Tag line>{s.unknown}</Tag>;
  return (
    <span className="row wrap" title={s.hint}>
      {!plain && <span className="sm mut">{s.on}</span>}
      {outside.machines.map((name) =>
        plain ? <Tag key={name} line>{name}</Tag> : <UiLink key={name} className="mono sm" href={paths.machine(name)}>{name}</UiLink>,
      )}
    </span>
  );
}
