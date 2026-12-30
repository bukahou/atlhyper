/** 外面的机器上的应用：机器页上那张卡片。中文在 ui-machine-apps-zh.ts。 */
import type { machineAppsZh } from "./ui-machine-apps-zh";

export const machineAppsEn: typeof machineAppsZh = {
  title: "Applications",
  count: "{n} {n|service|services}",
  last: "Last request",
  alsoOn: "Also runs on {machines}; the numbers are for all of them",
  off: "Traces of applications are not collected on this machine. With applications that use OpenTelemetry, adding this shows their services, traces and errors.",
  rerun: "It is chosen; run the command on this machine again to start.",
  switching: "It is chosen and starts within a minute, without a command.",
  notListening: "The ports are not open, so applications cannot send anything.",
  empty: "Nothing has arrived yet. Set up an application as below; it shows up here a minute or two after its first requests.",
  dropped: {
    traces: "{n} {n|span|spans} of traces ({size}) were not stored in the last hour: at most {limit} per minute are kept for one machine. Request counts are lower than they really are.",
    metrics: "{n} metrics of applications ({size}) were not stored in the last hour: at most {limit} per minute are kept for one machine.",
    logs: "{n} log lines sent by applications ({size}) were not stored in the last hour: at most {limit} per minute are kept for one machine.",
  },
  how: {
    title: "How to connect an application",
    any: "Plain OpenTelemetry, nothing of ours to install: give the application these environment variables. No server address and no token are needed.",
    plain: "Running directly on the machine",
    dockerRun: "Started with docker run",
    compose: "Started with Compose",
    firewall: "If containers cannot connect and the firewall ufw is on, allow this ({address} is the address Docker gives to this machine, not one on your network):",
    noDocker: "Docker was not found, so applications in containers cannot send yet.",
    grpc: "With gRPC, the port is {port}.",
    limit: "About {n} {n|span|spans} of traces per minute are kept for one machine; more are dropped, and how many is shown here. While disconnected, up to 150 MB are kept on the machine.",
  },
};
