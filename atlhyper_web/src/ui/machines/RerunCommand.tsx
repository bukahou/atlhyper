"use client";

/**
 * 在那台机器上再跑一次的命令；送到哪、用哪枚令牌照它原来的。用哪一条由主控定：装着的程序核对得了安装脚本时是它自己的那条，
 * 别的是下载脚本的那条，脚本从打开网页用的这个地址下（配置里写着对外地址时用那个）
 */
import type { Machine } from "@/api/machines";
import { useI18n } from "@/i18n/context";
import { readMasterAddress, updateCommand } from "@/lib/machine-command";
import { CopyLine } from "@/ui/primitives/CopyLine";

export function RerunCommand({ machine, publicUrl }: { machine: Machine; publicUrl: string }) {
  const { t } = useI18n();
  const address = readMasterAddress(publicUrl || window.location.origin);
  return <CopyLine text={machine.rerunCommand || updateCommand(address.url)} failed={t.ui.machines.install.copyFailed} />;
}
