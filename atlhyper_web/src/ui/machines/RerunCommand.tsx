"use client";

/** 在那台机器上再跑一次的命令。脚本从打开网页用的这个地址下（配置里写着对外地址时用那个）；送到哪、用哪枚令牌照它原来的 */
import { useI18n } from "@/i18n/context";
import { readMasterAddress, updateCommand } from "@/lib/machine-command";
import { CopyLine } from "@/ui/primitives/CopyLine";

export function RerunCommand({ publicUrl }: { publicUrl: string }) {
  const { t } = useI18n();
  const address = readMasterAddress(publicUrl || window.location.origin);
  return <CopyLine text={updateCommand(address.url)} failed={t.ui.machines.install.copyFailed} />;
}
