"use client";

/**
 * 变更列表的一行：时刻 · 对象 · 改了什么（换到哪一版）· 来源；同一次发布的几个组件后端已合成一行。
 * 发布的下面另写一句之后有没有变差（几个服务、谁变慢了；后端算好存着的），变差了、还没好的是黄的。
 * 点开写全：完整的镜像地址、来源的依据、发布带进来的提交。全集群的变更页、总览、事件详情、服务详情、资源抽屉共用。
 */
import { ObjectTile } from "@/ui/identity/ObjectTile";
import { useState } from "react";
import type { ChangeItem, ChangeRow as Row } from "@/api/changes";
import { useCan } from "@/hooks/useCan";
import { useI18n } from "@/i18n/context";
import { ReleaseCommits } from "@/ui/code/ReleaseCommits";
import { releaseAfterText } from "@/ui/release/after-text";
import { shortDateTime } from "@/ui/format/time";
import { Icon } from "@/ui/primitives/icons";
import { changeEntityLabel, changeLine, changeText } from "./change-text";

interface Props {
  row: Row;
  now: Date;
  showEntity?: boolean;
  /** 排在时间线里：时刻由时间线写，这里不再写 */
  inTimeline?: boolean;
}

export function ChangeRow({ row, now, showEntity = false, inTimeline = false }: Props) {
  const { t } = useI18n();
  const canCode = useCan()("code.read");
  const [open, setOpen] = useState(false);
  const [commits, setCommits] = useState(false);
  const line = changeLine(row, t.ui.resources);
  const single = row.items.length === 1;
  const after = releaseAfterText(row.after, t.ui.releaseAfter, t.ui.join);
  return (
    <div className={`chg${inTimeline ? " in-tl" : ""}${showEntity ? "" : " no-entity"}`}>
      <button type="button" className="chg-ln" aria-expanded={open} onClick={() => setOpen((v) => !v)}>
        {!inTimeline && <time>{shortDateTime(row.at, now)}</time>}
        {showEntity && <b>{single && <ObjectTile {...row.items[0].entity} />}{line.entity}</b>}
        <span className="chg-what">
          {line.title}
          {line.notes && <small className={row.release ? "chg-parts" : undefined}> · {line.notes}</small>}
        </span>
        <span className="chg-by">{line.origin}</span>
        <Icon name="right" />
        {after && <span className={`chg-after${row.after?.tone === "warn" ? " warn" : ""}`}>{after}</span>}
      </button>
      {/* 指针移上来、键盘走到时才显出来；没有指针的设备在展开后点 */}
      {canCode && single && row.items[0].kind === "rollout" && !open && (
        <button
          type="button"
          className="btn sm chg-go"
          onClick={() => {
            setCommits(true);
            setOpen(true);
          }}
        >
          {t.ui.code.showCommits}
        </button>
      )}
      {open && (
        <div className="chg-more">
          {row.items.map((item) => (
            <ChangeFacts key={item.id} item={item} named={!single} now={now} commits={commits} />
          ))}
        </div>
      )}
    </div>
  );
}

/** 展开后的一条：几个组件合成一行时先写是哪个对象、几点 */
function ChangeFacts({ item, named, now, commits }: { item: ChangeItem; named: boolean; now: Date; commits: boolean }) {
  const { t } = useI18n();
  const text = changeText(item, t.ui.resources);
  return (
    <div className="chg-facts">
      <b>{[named && changeEntityLabel(item), named && shortDateTime(item.at, now), text.title].filter(Boolean).join(" · ")}</b>
      {[...text.sub, named ? releaseAfterText(item.after, t.ui.releaseAfter, t.ui.join) : ""].filter(Boolean).map((line) => (
        <p key={line}>{line}</p>
      ))}
      {item.kind === "rollout" && <ReleaseCommits workload={item.entity.key} at={item.at} defaultOpen={commits} />}
    </div>
  );
}
