"use client";

/** 怎么开：能复制的一行、说明的链接、或请人从外面打开试一次 */
import { useMutation } from "@tanstack/react-query";
import { useI18n } from "@/i18n/context";
import { confirmProbeOutsideMutation } from "@/queries/probes";
import type { EnvironmentHow } from "@/types/environment";
import { environmentLink } from "@/ui/environment/links";
import { fill } from "@/lib/format/template";
import { useCan } from "@/hooks/useCan";
import { Btn, UiLink } from "@/ui/primitives/basic";
import { CopyLine } from "@/ui/primitives/CopyLine";
import { LockedAction } from "@/ui/states/Locked";

export function HowTo({ how, clusterId }: { how: EnvironmentHow; clusterId: string }) {
  const { t, language } = useI18n();
  const e = t.ui.environment;
  if (how.kind === "confirm_outside") return <ConfirmOutside hosts={how.hosts} clusterId={clusterId} />;
  return (
    <>
      {how.kind === "setting" && <p className="mut2">{e.settingHint}</p>}
      {how.kind === "argument" && <p className="mut2">{e.argumentHint}</p>}
      {how.code !== "" && <CopyLine text={how.code} failed={e.copyFailed} />}
      {how.link !== "" && <UiLink href={environmentLink(how.link, language)} className="env-link">{e.links[how.link]}</UiLink>}
    </>
  );
}

/** 从外面打得开的点一下就记下：谁、什么时候，以后不再拿它报事件；要改探测设置的权限 */
function ConfirmOutside({ hosts, clusterId }: { hosts: string[]; clusterId: string }) {
  const { t } = useI18n();
  const e = t.ui.environment;
  const can = useCan();
  const confirm = useMutation(confirmProbeOutsideMutation());
  return (
    <>
      <div className="chips">
        {hosts.map((host) => {
          const label = fill(e.confirmOutside, { host });
          return can("slo.manage") ? (
            <Btn key={host} small disabled={confirm.isPending} onClick={() => confirm.mutate({ host, clusterId, reachable: true })}>{label}</Btn>
          ) : (
            <LockedAction key={host} need="slo.manage">{label}</LockedAction>
          );
        })}
      </div>
      {confirm.isError && <p className="hot">{e.confirmFailed}</p>}
    </>
  );
}
