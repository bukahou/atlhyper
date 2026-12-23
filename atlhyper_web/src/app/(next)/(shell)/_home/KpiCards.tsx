"use client";

/**
 * 四个数：请求量、错误率、P95 延迟、风险分。值、颜色、下面那句与曲线都由后端给；这里只管数的显示写法。
 * 前三个来自入口 SLO、风险分随 K8s 快照更新：对应的信号断了时数与曲线变淡，下面那句换成「数据旧了 · 最后是…」。
 */
import type { BriefKPI, OverviewBrief } from "@/api/insight";
import { useI18n } from "@/i18n/context";
import { Sparkline } from "@/ui/charts/Sparkline";
import { msText, rpsText } from "@/ui/format/number";
import { usePhraseText } from "@/ui/insight/usePhraseText";
import { Dot, Skeleton } from "@/ui/primitives/basic";
import { useNoTelemetry } from "@/ui/states/NoTelemetry";
import { useSignalStale } from "@/ui/states/Stale";
import { kpiWindowText } from "./kpi-window";
import { viewErrorCode } from "@/lib/view-error";

const KEYS = ["rps", "error_rate", "p95", "risk"] as const;

export function KpiCards({ brief, pending, error }: { brief?: OverviewBrief; pending: boolean; error: unknown }) {
  const { t } = useI18n();
  const h = t.ui.home;
  const text = usePhraseText();
  const sloStale = useSignalStale("slo");
  const snapshotStale = useSignalStale("k8s");
  const noTelemetry = useNoTelemetry();
  const shown = (k: BriefKPI): [string, string] => {
    if (k.value === null) return ["—", ""];
    switch (k.unit) {
      case "rps":
        return [rpsText(k.value, t.ui.services.units.perSec), ""];
      case "ms":
        return [msText(k.value, t.ui.services.units), ""];
      case "percent":
        return [k.value.toFixed(2), h.units.percent];
      default:
        return [String(Math.round(k.value)), h.units.score];
    }
  };
  return (
    <>
      {KEYS.map((key) => {
        const k = brief?.kpis.find((x) => x.key === key);
        const tone = k && k.tone !== "ok" ? k.tone : "";
        const [value, unit] = k ? shown(k) : ["—", ""];
        const stale = key === "risk" ? snapshotStale : sloStale;
        return (
          <section key={key} className="card kpi c3">
            <div className="kpi-t">
              <span>{h.kpi[key]}</span>
              {tone && <Dot tone={tone} />}
            </div>
            {/* 数按什么时间算、曲线是哪一段：都随简报下发 */}
            {brief && k && <div className="mut2 xs">{kpiWindowText(k, brief, h)}</div>}
            {k ? (
              <div className={stale ? "is-stale" : undefined}>
                <div className={stale ? "stale-body" : undefined}>
                  <div className="kpi-v">
                    <strong>{value}</strong>
                    {unit && <small>{unit}</small>}
                  </div>
                </div>
                <p>{noTelemetry && key !== "risk" ? t.ui.states.noTelemetryShort : (stale ?? text(k.note))}</p>
                <div className={stale ? "stale-body" : undefined}>
                  <Sparkline values={k.series.filter((v): v is number => v !== null)} tone={tone} />
                </div>
              </div>
            ) : pending ? (
              <Skeleton width="50%" />
            ) : (
              // 简报没取到：四个数都没有，不留一张空卡
              <>
                <div className="kpi-v"><strong>—</strong></div>
                <p>{viewErrorCode(error) === "no_snapshot" ? t.ui.states.noSnapshotShort : t.ui.states.loadFailed}</p>
              </>
            )}
          </section>
        );
      })}
    </>
  );
}
