"use client";

/**
 * 「告警条件」页签下方：系统自带的检测（发现什么、怎么判断、启用）。
 * 判断用的参数由后端给（与检测代码同一出处），这里只填进句子。没有 notify.manage 时用演示数据。
 */
import { useMutation, useQuery } from "@tanstack/react-query";
import { toast } from "sonner";
import type { Detector, DetectorList } from "@/api/detectors";
import { useI18n } from "@/i18n/context";
import { detectorsQuery, setDetectorMutation } from "@/queries/detectors";
import { MOCK_DETECTORS } from "@/mock/notify";
import { fill } from "@/ui/format/template";
import { Switch } from "@/ui/primitives/basic";
import { Hint } from "@/ui/primitives/Hint";
import { LongText } from "@/ui/primitives/LongText";
import { Card } from "@/ui/primitives/layout";
import { Table } from "@/ui/primitives/table";
import { useNoTelemetry } from "@/ui/states/NoTelemetry";
import { QueryBlock } from "@/ui/states/QueryBlock";
import { detectorHow } from "./detector-how";
import type { Mode } from "./mode";

export function DetectorsCard({ mode }: { mode: Mode }) {
  const real = mode === "real";
  const list = useQuery(detectorsQuery(real));
  if (!real) return <DetectorsView list={MOCK_DETECTORS} real={false} />;
  return <QueryBlock query={list}>{(l) => <DetectorsView list={l} real />}</QueryBlock>;
}

/** 靠从外面探测的结果判的两项 */
const FROM_OUTSIDE = new Set<Detector["key"]>(["probe_unreachable", "cert_expiring"]);

function DetectorsView({ list, real }: { list: DetectorList; real: boolean }) {
  const { t } = useI18n();
  const b = t.ui.notify.cond.builtin;
  const noTelemetry = useNoTelemetry() && real;
  const save = useMutation(setDetectorMutation());
  const toggle = (d: Detector, enabled: boolean) =>
    save.mutate(
      { key: d.key, enabled },
      {
        onSuccess: () => toast(fill(enabled ? b.enabledToast : b.disabledToast, { name: b.names[d.key] })),
        onError: () => toast.error(b.failed),
      },
    );

  return (
    <Card title={b.title} aside={<><span>{b.aside}</span><Hint>{b.note}</Hint></>}>
      <Table
        label={b.title}
        stack
        columns={[
          { key: "what", header: b.colWhat, width: "minmax(130px,1fr)" },
          { key: "how", header: b.colHow, width: "minmax(240px,2.4fr)", wrap: true },
          { key: "on", header: t.ui.notify.cond.colEnabled, width: "56px" },
        ]}
        rows={list.detectors.map((d) => ({
          key: d.key,
          cells: {
            what: <b>{b.names[d.key]}</b>,
            // 平时一行；点开按句分行写（文案里的换行）
            how: <LongText>{fill(b.withOpens, { how: detectorHow(d, t.ui.notify), opens: b.opens[d.opens] ?? "" }) + (noTelemetry && FROM_OUTSIDE.has(d.key) ? b.noProbes : "")}</LongText>,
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
    </Card>
  );
}
