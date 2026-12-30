/** 外面的机器上的 Docker 容器的英文文案。中文在 ui-machine-containers-zh.ts。 */
import type { machineContainersZh } from "./ui-machine-containers-zh";

export const machineContainersEn: typeof machineContainersZh = {
  title: "Containers",
  running: "{n} running",
  stopped: "{n} stopped",
  cols: { container: "Container", image: "Image", cpu: "CPU", memory: "Memory", restarts: "Restarts", state: "State", more: "" },
  state: { running: "Running · {time}", stopped: "Stopped {time} ago", unknown: "Not known right now" },
  why: {
    "": "",
    one_off: "Started once with compose run; no alert when it stops",
    unnamed: "Started without a name; no alert when it stops",
    short: "Stopped soon after it started; not treated as a problem",
    comes_and_goes: "It usually comes and goes; no alert when it stops",
    together: "Its whole group stopped together; not treated as a problem",
    reboot: "It did not start after the machine rebooted; no alert",
  },
  short: { ok: "None running", off: "Not collected", missing: "No Docker", denied: "Not readable", waiting: "—", gone: "Docker not seen" },
  line: {
    ok: "",
    off: "Docker is not collected on this machine. Add it under “Change what is collected”, then run the command again.",
    missing: "Docker was not running, or not installed, when the command ran. Run the command again once it is up.",
    denied: "The Docker socket of this machine cannot be used, so its containers cannot be seen.",
    waiting: "No container data yet. It arrives a minute or two after installing.",
    gone: "No data from Docker for several minutes; Docker has probably stopped. Below is what was last seen.",
  },
  empty: "Docker is running, but there are no containers right now.",
  hint: "Only containers that usually stay up are reported: stopped for 5 minutes, not started again and not removed. Whether one exited on its own or was stopped by someone cannot be told from here.",
  quiet: "No alerts",
  menu: "Manage container {name}",
  turnQuiet: "Stop alerting for this container",
  turnLoud: "Alert for this container again",
  nowQuiet: "Noted: when {name} stops it is only shown here, without an alert",
  nowLoud: "Noted: you will be alerted when {name} stops",
};
