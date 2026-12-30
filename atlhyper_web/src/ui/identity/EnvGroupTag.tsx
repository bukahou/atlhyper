"use client";

import { useEnvChoice } from "@/ui/hooks/useEnvGroup";
import { useEnvGroupName } from "@/ui/shell/EnvSwitch";

/** 列着全部环境的地方（事件）写明这一条是哪个环境的；集群里只有一组环境、或说不出来时不写 */
export function EnvGroupTag({ group }: { group: string | undefined }) {
  const nameOf = useEnvGroupName();
  const { environments, production } = useEnvChoice();
  if (!group || environments.length <= 1) return null;
  return <span className={`env${group === production ? " p" : ""}`}>{nameOf(group)}</span>;
}
