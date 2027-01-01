"use client";

/**
 * 新建 / 修改告警条件时的回放：「照这个条件，过去 7 天会触发几次」。点了才查（要经 Agent 聚合 7 天的历史）；
 * 条件改了之后结果作废，提示再回放。触发几次、每点多长都由后端给。
 */
import type { ReactNode } from "react";
import { useMutation } from "@tanstack/react-query";
import type { ConditionInput } from "@/api/conditions";
import { useI18n } from "@/i18n/context";
import { previewConditionMutation } from "@/queries/conditions";
import { fill } from "@/lib/format/template";
import { shortDateTime, spanText } from "@/lib/format/time";
import { Btn } from "@/ui/primitives/basic";
import { Icon } from "@/ui/primitives/icons";

const SHOWN = 5;

export function ConditionPreviewLine({ input }: { input: ConditionInput }) {
  const { t } = useI18n();
  const p = t.ui.notify.cond.modal.preview;
  const preview = useMutation(previewConditionMutation());
  const asked = preview.variables ? JSON.stringify(preview.variables) : "";
  const stale = asked !== "" && asked !== JSON.stringify(input);
  const span = (s: number) => spanText(s, t.ui.notify.duration);
  const r = preview.data;

  let body: ReactNode = null;
  if (preview.isPending) body = <p>{p.running}</p>;
  else if (preview.isError) body = <p>{p.failed}</p>;
  else if (stale) body = <p>{p.stale}</p>;
  else if (r && !r.supported) body = <p>{r.unsupportedReason ? p.unsupportedReason[r.unsupportedReason] : p.unsupported}</p>;
  else if (r && r.evaluatedPoints === 0) body = <p>{fill(p.noData, { days: r.daysBack })}</p>;
  else if (r && r.fireCount === 0) body = <p><b>{r.dataFrom ? fill(p.noneSince, { at: shortDateTime(r.dataFrom, new Date()) }) : fill(p.none, { days: r.daysBack })}</b> {r.stepSeconds > 0 && fill(p.step, { step: span(r.stepSeconds) })}</p>;
  else if (r) {
    const recent = [...r.fires].reverse().slice(0, SHOWN);
    body = (
      <p>
        <b>{r.dataFrom ? fill(p.someSince, { at: shortDateTime(r.dataFrom, new Date()), n: r.fireCount }) : fill(p.some, { days: r.daysBack, n: r.fireCount })}</b>
        {recent.map((f) => fill(p.fire, { time: shortDateTime(f.at, new Date()), d: span(f.durationSeconds) })).join(t.ui.join.list)}
        {r.fireCount > SHOWN && ` ${fill(p.more, { n: r.fireCount - SHOWN })}`} {fill(p.step, { step: span(r.stepSeconds) })}
      </p>
    );
  }

  return (
    <div className="ai-line">
      <Icon name="spark" className="ic" />
      <div className="grow stack">
        {body}
        <span>
          <Btn small disabled={preview.isPending || input.name === ""} onClick={() => preview.mutate(input)}>{p.run}</Btn>
        </span>
      </div>
    </div>
  );
}
