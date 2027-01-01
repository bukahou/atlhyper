"use client";

/**
 * SLO、日志、服务这几页为什么没有数据（后端判的，与环境体检同一份）：直接说原因，有做法的带过去。
 * 有数据、还没取到、取不到时给 otherwise（原来那句「还没有收到过」）
 */
import type { ReactNode } from "react";
import { useQuery } from "@tanstack/react-query";
import { useI18n } from "@/i18n/context";
import { useCurrentCluster } from "@/hooks/useCurrentCluster";
import { environmentBriefQuery } from "@/queries/environment";
import type { EnvironmentPage } from "@/types/environment";
import { fill } from "@/lib/format/template";
import { paths } from "@/lib/paths";
import { UiLink } from "@/ui/primitives/basic";
import { useEnvironmentText } from "./useEnvironmentText";

export function MissingReason({ page, otherwise = null }: { page: EnvironmentPage; otherwise?: ReactNode }) {
  const { t } = useI18n();
  const e = t.ui.environment;
  const { say } = useEnvironmentText();
  const { clusterId } = useCurrentCluster();
  const query = useQuery(environmentBriefQuery(clusterId));
  const reason = query.data?.reasons[page];
  const why = reason ? say(reason.text) : "";
  if (!reason || why === "") return <>{otherwise}</>;
  return (
    <p className="env-why">
      {fill(e.reasons[page], { why })} <UiLink href={paths.environment()}>{reason.steps ? e.reasonOpen : e.reasonMore}</UiLink>
    </p>
  );
}
