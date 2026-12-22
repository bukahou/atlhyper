"use client";

/**
 * 变更时间线的一行：时刻（· 对象）· 改了什么，下面是补充与来源（后端判好，这里只拼文案）；发布可以点开看带进来的提交。
 * 全集群的变更页、总览、事件详情、服务详情、资源抽屉共用。
 */
import type { ChangeItem } from "@/api/changes";
import { useI18n } from "@/i18n/context";
import { ReleaseCommits } from "@/ui/code/ReleaseCommits";
import { shortDateTime } from "@/ui/format/time";
import { Dot } from "@/ui/primitives/basic";
import { changeText } from "./change-text";

/** 对象那一段：命名空间/名字；不分对象的设置（AI 档位等）标题里已经说了是哪一类，不写 */
export function changeEntityLabel(item: ChangeItem): string {
  if (item.entity.kind === "setting") return "";
  return item.entity.namespace ? `${item.entity.namespace}/${item.entity.name}` : item.entity.name;
}

export function ChangeRow({ item, now, showEntity = false, inTimeline = false }: { item: ChangeItem; now: Date; showEntity?: boolean; /** 排在时间线里：时刻与圆点由时间线画，这里不再写 */ inTimeline?: boolean }) {
  const { t } = useI18n();
  const text = changeText(item, t.ui.resources);
  const entity = showEntity ? changeEntityLabel(item) : "";
  return (
    <div className={inTimeline ? "if-chg" : "inc done"}>
      {!inTimeline && <Dot tone="" />}
      <b>{[!inTimeline && shortDateTime(item.at, now), entity, text.title].filter(Boolean).join(" · ")}</b>
      {text.sub.length > 0 && <span>{text.sub.join("；")}</span>}
      {item.kind === "rollout" && (
        <div className="inc-x">
          <ReleaseCommits workload={item.entity.key} at={item.at} />
        </div>
      )}
    </div>
  );
}
