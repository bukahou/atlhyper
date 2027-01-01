"use client";

/** 存着的历史图上面的一句：一个点是多长、线与带各是什么；从哪一刻起才有数（比选的晚时才写），图因此从近一点画起时也写明 */
import { useI18n } from "@/i18n/context";
import { fill } from "@/lib/format/template";
import { shortDateTime, spanText } from "@/lib/format/time";
import { useNow } from "@/ui/hooks/useNow";
import { drawnSpan } from "./history";

interface Props {
  /** machine：最低到最高；service：最少到最多、最慢的一小时 */
  of: "machine" | "service";
  start: string;
  end: string;
  dataFrom?: string;
  stepSeconds: number;
}

export function HistoryNote({ of, start, end, dataFrom, stepSeconds }: Props) {
  const { t } = useI18n();
  const h = t.ui.history;
  const now = useNow(60_000);
  const span = drawnSpan(start, end, dataFrom, stepSeconds * 1000);
  const late = dataFrom !== undefined && Date.parse(dataFrom) > Date.parse(start);
  return (
    <p className="mg-no hs-note">
      {[
        h[of][stepSeconds >= 86400 ? "day" : "hour"],
        late && fill(h.since, { time: shortDateTime(dataFrom, now) }),
        span.shortened && fill(h.near, { span: spanText((span.to - span.from) / 1000, t.ui.time.span) }),
      ].filter(Boolean).join(t.ui.join.sentence)}
    </p>
  );
}
