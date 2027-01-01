"use client";

/** 一个集群的环境体检：几样要做、几件要留意；打开时先把当前集群换成它 */
import { useRouter } from "next/navigation";
import { useI18n } from "@/i18n/context";
import { useClusterStore } from "@/store/clusterStore";
import type { EnvironmentCluster } from "@/types/environment";
import { useEnvironmentText } from "@/ui/environment/useEnvironmentText";
import { paths } from "@/lib/paths";

export function EnvironmentLine({ check }: { check: EnvironmentCluster | undefined }) {
  const { t } = useI18n();
  const { say } = useEnvironmentText();
  const router = useRouter();
  const setCurrent = useClusterStore((st) => st.setCurrentCluster);
  if (!check) return null; // 还在取、没取到（清单上面写一句），或这个集群从来没有报上来过（卡片上面那句已经说了）
  const open = () => {
    setCurrent(check.clusterId);
    router.push(paths.environment());
  };
  return (
    <p className={check.todo > 0 ? "sm" : "sm mut2"}>
      {t.ui.environment.title}{t.ui.join.colon}{say(check.text)} <button type="button" className="env-link" onClick={open}>{t.ui.clusters.openEnvironment}</button>
    </p>
  );
}
