"use client";

/**
 * 「告警条件」页签下方：系统自带的检测（发现什么、怎么判断、启用）。
 * 判断用的参数由后端给（与检测代码同一出处），这里只填进句子。没有 notify.manage 时用演示数据。
 */
import { useMutation, useQuery } from "@tanstack/react-query";
import { toast } from "sonner";
import type { Detector, DetectorList, DetectorReason } from "@/api/detectors";
import { useI18n } from "@/i18n/context";
import { detectorsQuery, setDetectorMutation } from "@/queries/detectors";
import { MOCK_DETECTORS } from "@/mock/notify";
import { fill } from "@/ui/format/template";
import { spanText } from "@/ui/format/time";
import { Switch } from "@/ui/primitives/basic";
import { Card } from "@/ui/primitives/layout";
import { Table } from "@/ui/primitives/table";
import { QueryBlock } from "@/ui/states/QueryBlock";
import type { Mode } from "./mode";

export function DetectorsCard({ mode }: { mode: Mode }) {
  const real = mode === "real";
  const list = useQuery(detectorsQuery(real));
  if (!real) return <DetectorsView list={MOCK_DETECTORS} real={false} />;
  return <QueryBlock query={list}>{(l) => <DetectorsView list={l} real />}</QueryBlock>;
}

function DetectorsView({ list, real }: { list: DetectorList; real: boolean }) {
  const { t } = useI18n();
  const b = t.ui.notify.cond.builtin;
  const save = useMutation(setDetectorMutation());
  // 心跳的门槛常在一分钟以内（如 45 秒）：不足一分钟时写秒，⛔ 不四舍五入成「1 分钟」
  const span = (s: number) => (s < 60 ? fill(t.ui.notify.duration.seconds, { n: s }) : spanText(s, t.ui.notify.duration));

  const how = (d: Detector): string => {
    const p = d.params;
    switch (d.key) {
      case "baseline":
        return fill(b.how.baseline, { window: p.windowSamples ?? 0, sigma: p.sigma ?? 0, warmup: p.warmupSamples ?? 0 });
      case "container": {
        // 两个代码同一个说法（拉不到镜像）时只写一次
        const labels = (p.reasons ?? []).map((r: DetectorReason) => fill(b.reasons[r], { d: span(p.recentCrashSeconds ?? 0) }));
        return fill(b.how.container, { reasons: Array.from(new Set(labels)).join(b.reasonSep) });
      }
      case "agent_offline":
        return fill(b.how.agent_offline, { d: span(p.offlineSeconds ?? 0) });
      case "probe_unreachable":
        return fill(b.how.probe_unreachable, { n: p.failAfter ?? 0, d: span(p.probeIntervalSeconds ?? 0) });
      case "cert_expiring":
        return fill(b.how.cert_expiring, { days: p.certWarnDays ?? 0, lookback: p.certRenewLookbackDays ?? 0 });
    }
  };

  const toggle = (d: Detector, enabled: boolean) =>
    save.mutate(
      { key: d.key, enabled },
      {
        onSuccess: () => toast(fill(enabled ? b.enabledToast : b.disabledToast, { name: b.names[d.key] })),
        onError: () => toast.error(b.failed),
      },
    );

  return (
    <Card title={b.title} aside={<span>{b.aside}</span>}>
      <Table
        label={b.title}
        columns={[
          { key: "what", header: b.colWhat, width: "minmax(130px,1fr)" },
          { key: "how", header: b.colHow, width: "minmax(240px,2.4fr)", wrap: true },
          { key: "on", header: t.ui.notify.cond.colEnabled, width: "56px" },
        ]}
        rows={list.detectors.map((d) => ({
          key: d.key,
          cells: {
            what: <b>{b.names[d.key]}</b>,
            how: fill(b.withOpens, { how: how(d), opens: b.opens[d.opens] ?? "" }),
            on: (
              <Switch
                on={d.enabled}
                label={`${b.names[d.key]} · ${t.ui.notify.cond.colEnabled}`}
                disabled={!real || save.isPending}
                onChange={real ? (next) => toggle(d, next) : undefined}
              />
            ),
          },
        }))}
      />
      <div className="card-ft">{b.note}</div>
    </Card>
  );
}
