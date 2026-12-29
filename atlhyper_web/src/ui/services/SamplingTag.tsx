"use client";

import { useI18n } from "@/i18n/context";
import { Tag } from "@/ui/primitives/basic";
import { samplingText, type Sampling } from "./sampling";

/** 「采样 10%」：应用只送来一部分链路。全送的不显示 */
export function SamplingTag({ sampling }: { sampling: Sampling | null | undefined }) {
  const { t } = useI18n();
  const texts = t.ui.services.sampling;
  if (!sampling) return null;
  return (
    <Tag tone={sampling.scaled ? "" : "warn"} title={samplingText(sampling, texts, "detail")}>
      {samplingText(sampling, texts, "tag")}
    </Tag>
  );
}
