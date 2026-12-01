"use client";

/**
 * 四个数：请求量、错误率、P95 延迟、风险分。值、颜色、下面那句与曲线都由后端给；这里只管数的显示写法。
 */
import type { BriefKPI, OverviewBrief } from "@/api/insight";
import { useI18n } from "@/i18n/context";
import { Sparkline } from "@/ui/charts/Sparkline";
import { msText, rpsText } from "@/ui/format/number";
import { usePhraseText } from "@/ui/insight/usePhraseText";
import { Dot, Skeleton } from "@/ui/primitives/basic";

const KEYS = ["rps", "error_rate", "p95", "risk"] as const;

export function KpiCards({ brief, pending }: { brief?: OverviewBrief; pending: boolean }) {
  const { t } = useI18n();
  const h = t.ui.home;
  const text = usePhraseText();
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
        return (
          <section key={key} className="card kpi c3">
            <div className="kpi-t">
              <span>{h.kpi[key]}</span>
              {tone && <Dot tone={tone} />}
            </div>
            {k ? (
              <>
                <div className="kpi-v">
                  <strong>{value}</strong>
                  {unit && <small>{unit}</small>}
                </div>
                <p>{text(k.note)}</p>
                <Sparkline values={k.series.filter((v): v is number => v !== null)} tone={tone} />
              </>
            ) : (
              pending && <Skeleton width="50%" />
            )}
          </section>
        );
      })}
    </>
  );
}
