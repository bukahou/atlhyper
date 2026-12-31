/**
 * 「加一台机器」给的那条命令：里面的地址由那台机器去连。
 * 地址默认是打开网页用的这个（主控配置里写着对外地址时用那个），可以改；改成什么样都要拼得出一条安全的命令。
 */

/** invalid：不是一个 http(s) 地址；own_computer：localhost 这一类，指的是那台机器自己 */
export type AddressProblem = "invalid" | "own_computer";

export interface MasterAddress {
  /** 拼进命令的样子；不成地址时为空 */
  url: string;
  problem: AddressProblem | null;
  /** http：令牌与数据在路上没有加密 */
  plain: boolean;
}

// 只剩这些字符时放进命令行不用加引号（IPv6 另带方括号）
const SAFE_HOST = /^[A-Za-z0-9.:_-]+$|^\[[0-9A-Fa-f:.]+\](:\d+)?$/;
const OWN_COMPUTER = /^(localhost|.+\.localhost|127(\.\d+){3}|0\.0\.0\.0|\[::1\]|\[::\])$/;

export function readMasterAddress(text: string): MasterAddress {
  const bad: MasterAddress = { url: "", problem: "invalid", plain: false };
  let parsed: URL;
  try {
    parsed = new URL(text.trim());
  } catch {
    return bad;
  }
  if ((parsed.protocol !== "http:" && parsed.protocol !== "https:") || parsed.username || parsed.password || !SAFE_HOST.test(parsed.host)) return bad;
  // 主控总在根上：从地址栏贴过来的带着页面的那一段，去掉
  return { url: parsed.origin, problem: OWN_COMPUTER.test(parsed.hostname) ? "own_computer" : null, plain: parsed.protocol === "http:" };
}

export const INSTALL_SCRIPT = "atlhyper-machine.sh";
export const REMOVE_COMMAND = `sudo sh ${INSTALL_SCRIPT} --remove`;

/** cron 那一行的命令前面加的一句（写全路径：cron 的 PATH 里不一定有这个目录），与让别的用户跑的也记下来的那条 */
export const RUN_PREFIX = "/usr/local/bin/atlhyper-run <name> -- ";
export const ALLOW_USER_COMMAND = "sudo atlhyper-run --allow <user>";

// 方括号（IPv6）在有的 shell 里会被当成通配符
const word = (s: string) => (s.includes("[") ? `'${s}'` : s);
const download = (url: string) => `curl -fsSLo ${INSTALL_SCRIPT} ${word(`${url}/machines/install.sh`)}`;

/** 登进那台机器之后跑的一条命令 */
export function installCommand(url: string, token: string): string {
  return `${download(url)} && sudo sh ${INSTALL_SCRIPT} --to ${word(url)} --token ${token}`;
}

/** 装过的机器上再跑一次：照现在的「收什么」来，地址与令牌用它存着的。装着的程序核对得了脚本时不用这条，见 RerunCommand */
export const updateCommand = (url: string) => `${download(url)} && sudo sh ${INSTALL_SCRIPT} --update`;
