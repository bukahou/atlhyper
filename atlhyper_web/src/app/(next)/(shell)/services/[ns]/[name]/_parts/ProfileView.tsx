"use client";

/**
 * 剖析页签里的一次剖析：火焰图（底色分自己的代码 / 库 / 停住的地方）与占得最多的。数与说法由后端给，这里只画与按单位格式化。
 */
import type { Profile } from "@/api/profiles";
import { useI18n } from "@/i18n/context";
import { formatBytes } from "@/lib/format";
import { FlameChart } from "@/ui/charts/FlameChart";
import { msText } from "@/ui/format/number";
import { fill } from "@/ui/format/template";
import { shortDateTime } from "@/ui/format/time";
import { useNow } from "@/ui/hooks/useNow";
import { MeterValue, Skeleton } from "@/ui/primitives/basic";
import { Card, CardBody } from "@/ui/primitives/layout";
import { Table } from "@/ui/primitives/table";
import { LoadFailed } from "@/ui/states/LoadFailed";
import type { UseQueryResult } from "@tanstack/react-query";

type Unit = Profile["total"]["unit"];

function useFormat() {
  const { t } = useI18n();
  const p = t.ui.profiles;
  return (v: number, unit: Unit): string => {
    switch (unit) {
      case "nanoseconds":
        return msText(v / 1e6, t.ui.services.units);
      case "bytes":
        return formatBytes(v, 1);
      case "goroutines":
        return fill(p.units.goroutines, { n: v });
    }
  };
}

export function ProfileView({
  query,
  on,
}: {
  query: UseQueryResult<Profile>;
  /** 选中了哪一次（一次都没抓过时为假，这一块不出现） */
  on: boolean;
}) {
  const detail = query.data;
  const { t } = useI18n();
  const p = t.ui.profiles;
  const format = useFormat();
  const now = useNow(60_000);
  if (on && query.isPending) {
    return (
      <Card className="c12">
        <CardBody>
          <Skeleton width="60%" />
        </CardBody>
      </Card>
    );
  }
  if (!detail) {
    if (!on || !query.isError) return null;
    return (
      <Card className="c12">
        <LoadFailed query={query} />
      </Card>
    );
  }
  const kind = detail.kind;
  const who =
    detail.requestedBy.kind === "plan"
      ? fill(p.byPlan, { id: detail.requestedBy.planId })
      : detail.requestedBy.name;
  const when = [
    shortDateTime(detail.capturedAt, now),
    detail.seconds > 0 ? fill(p.capturedFor, { s: detail.seconds }) : "",
  ]
    .filter(Boolean)
    .join(" · ");
  const blocked = kind === "goroutine";
  return (
    <>
      <Card
        title={p.flameTitle[kind]}
        aside={
          <span>
            {fill(p.capturedBy, { time: when, pod: detail.pod, who })}
          </span>
        }
        className="c12"
      >
        <FlameChart
          tree={detail.tree}
          label={p.flameTitle[kind]}
          format={(v) => format(v, detail.total.unit)}
          otherLabel={p.other}
          shareLabel={p.share}
        />
        <div className="chain-ft">
          <div className="legend">
            <span>
              <i className="own" />
              {p.legend.own}
            </span>
            <span>
              <i className="lib" />
              {p.legend.lib}
            </span>
            {blocked && (
              <span>
                <i className="hotf" />
                {p.legend.blocked}
              </span>
            )}
          </div>
          <span className="end">{p.legend.hint}</span>
        </div>
      </Card>
      <Card
        title={p.topTitle[kind]}
        aside={<span>{format(detail.total.value, detail.total.unit)}</span>}
        className="c7"
      >
        <Table
          label={p.topTitle[kind]}
          columns={[
            {
              key: "what",
              header: blocked ? p.topCols.whatBlocked : p.topCols.what,
              width: "minmax(200px,2fr)",
              wrap: true,
            },
            {
              key: "value",
              header: p.topCols.value,
              width: "minmax(150px,1fr)",
            },
          ]}
          rows={detail.top.map((x, i) => {
            const pct =
              detail.total.value > 0 ? (x.value / detail.total.value) * 100 : 0;
            return {
              key: `${i}-${x.label.raw}`,
              cells: {
                what: x.label.code ? (
                  (p.labels[x.label.code] ?? x.label.raw)
                ) : (
                  <span className="mono">{x.label.raw}</span>
                ),
                value: (
                  <MeterValue
                    value={pct}
                    tone={x.class === "blocked" ? "crit" : ""}
                  >
                    {`${format(x.value, detail.total.unit)} · ${pct.toFixed(1)}%`}
                  </MeterValue>
                ),
              },
            };
          })}
        />
      </Card>
    </>
  );
}
