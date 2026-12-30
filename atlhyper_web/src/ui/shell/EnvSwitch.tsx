"use client";

/**
 * 最上面选环境：按集群里真的有的几组列；只有一组时不出现。每一页跟着它，别的环境有没好的事件时标在那个按钮上。
 * 这一页按不了环境时变灰、旁边说一句。窄屏放不下，它是「筛选」里的一组（EnvFilterGroup）。
 */
import { usePathname } from "next/navigation";
import type { EnvironmentGroup } from "@/api/service-directory";
import { useI18n } from "@/i18n/context";
import { fill } from "@/ui/format/template";
import { isNotFound } from "@/lib/view-error";
import { useEnvChoice } from "@/ui/hooks/useEnvGroup";
import { Chip } from "@/ui/primitives/basic";
import { LoadFailed } from "@/ui/states/LoadFailed";
import { listsEveryEnv, needsCluster } from "./nav";
import { useIsEnvInUse } from "./range-use";

/** 一组环境写给人看的名字：认识的写「正式」「开发」，不认识的写它自己的名字 */
export function useEnvGroupName(): (group: string) => string {
  const { t } = useI18n();
  return (group) => t.ui.identity.groups[group] ?? group;
}

const useOpenNote = () => {
  const { t } = useI18n();
  const nameOf = useEnvGroupName();
  return (e: EnvironmentGroup) => (e.openIncidents > 0 ? fill(t.ui.identity.open, { env: nameOf(e.group), n: e.openIncidents }) : undefined);
};

/** 设置这类不看集群的页没有这一排，也不去取 */
export function EnvSwitch() {
  const pathname = usePathname();
  return needsCluster(pathname) ? <EnvButtons pathname={pathname} /> : null;
}

function EnvButtons({ pathname }: { pathname: string }) {
  const { t } = useI18n();
  const s = t.ui.identity;
  const { environments, production, group, choose, directory } = useEnvChoice();
  const nameOf = useEnvGroupName();
  const openNote = useOpenNote();
  const inUse = useIsEnvInUse();
  // 没取到时照实说列的是全部；集群还没有数据（404）时没有环境可选，不算没取到
  if (directory.isError && !directory.data && inUse && !isNotFound(directory.error)) return <LoadFailed query={directory} line what={s.failed} />;
  if (environments.length <= 1) return null;
  const note = inUse ? "" : listsEveryEnv(pathname) ? s.everyEnv : s.notHere;
  return (
    <div className={`envs${inUse ? "" : " off"}`} title={note || undefined}>
      <div className="seg" role="group" aria-label={s.pick}>
        {environments.map((e) => (
          <button key={e.group} type="button" className={e.group === production ? "p" : undefined} disabled={!inUse} aria-pressed={group === e.group} title={openNote(e)} onClick={() => choose(e.group)}>
            <i />
            {nameOf(e.group)}
            {e.openIncidents > 0 && <em>{e.openIncidents}</em>}
          </button>
        ))}
        <button type="button" disabled={!inUse} aria-pressed={group === ""} onClick={() => choose("")}>
          {s.all}
        </button>
      </div>
      {note && <small>{note}</small>}
    </div>
  );
}

/** 窄屏：现在看的环境，点它展开筛选 */
export function EnvChip({ onClick }: { onClick: () => void }) {
  const { t } = useI18n();
  const { environments, group } = useEnvChoice();
  const nameOf = useEnvGroupName();
  if (environments.length <= 1) return null;
  return <Chip on onClick={onClick}>{fill(t.ui.states.filterChip, { label: t.ui.services.env.switchLabel, value: group ? nameOf(group) : t.ui.identity.all })}</Chip>;
}

export function EnvFilterGroup() {
  const { t } = useI18n();
  const s = t.ui.identity;
  const { environments, group, choose } = useEnvChoice();
  const nameOf = useEnvGroupName();
  const openNote = useOpenNote();
  if (environments.length <= 1) return null;
  return (
    <div className="fgroup narrow-only" role="group" aria-label={s.pick}>
      <span>{t.ui.services.env.switchLabel}</span>
      {environments.map((e) => (
        <Chip key={e.group} on={group === e.group} title={openNote(e)} onClick={() => choose(e.group)}>
          {nameOf(e.group)}
          {e.openIncidents > 0 && <b className="hot">{e.openIncidents}</b>}
        </Chip>
      ))}
      <Chip on={group === ""} onClick={() => choose("")}>{s.all}</Chip>
    </div>
  );
}
