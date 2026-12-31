/** "What is using it" on the node and machine pages. Same shape as ui-who-uses-zh.ts */
import type { whoUsesZh } from "./ui-who-uses-zh";

export const whoUsesEn: typeof whoUsesZh = {
  title: "What is using it",
  now: "now",
  average: "average over this period",
  last: "last received, {time}",
  then: "at {time}",
  nothingThen: "nothing recorded at {time}",
  backNow: "Back to now",
  backAverage: "Back to the average",
  most: { cpu: "Most CPU", memory: "Most memory", disk: "Most disk activity" },
  each: { cpu: "CPU by program", memory: "Memory by program", disk: "Disk activity by program", read: "Disk reads by program", write: "Disk writes by program" },
  shows: { cpu: "CPU", memory: "Memory", disk: "Disk" },
  parts: { label: "What to show", disk: "Both", read: "Read", write: "Write" },
  hint: "Point at a moment on the chart and the lists above show that moment. Click to stay there.",
  named: { pods: "All Pods", other: "Everything else", session: "Other programs people are running" },
  kinds: { service: "service", timer: "scheduled", session: "run by a person", container: "container" },
  inside: "inside {unit}",
  notCounted: { cpu: "This system does not record CPU by program.", memory: "This system does not record memory by program.", disk: "This system does not record disk activity by program." },
  update: "Go to update",
  incident: {
    peak: {
      cpu: "When it started, CPU on {host} reached {total}", memory: "When it started, memory on {host} reached {total}",
      disk: "When it started, disk activity on {host} reached {total}", read: "When it started, disk reads on {host} reached {total}", write: "When it started, disk writes on {host} reached {total}",
    },
    before: "In the hour before it started, disk writes on {host} averaged {total}",
    mostly: ", mostly {who}.",
    spread: ", with no single program standing out.",
    one: "{name} ({amount})",
    idle: { peak: "When it started, programs on {host} were using next to nothing.", before: "In the hour before it started, programs on {host} wrote next to nothing." },
    unknown: "Cannot tell what was using {host} when it started. {why}",
    failed: "The lookup failed this time. Try again in a while.",
    see: "See {host} at that time",
  },
  states: {
    agent_old: "The Agent on this machine is an older one. Update it to see how much each program uses.",
    agent_old_node: "The Agent on this node is an older one. Upgrade the install package of this environment to see how much each program uses.",
    station_old: "The Station of this environment is an older one. Upgrade the install package to see how much each program uses.",
    not_on_mac: "How much each program uses is not available on a Mac yet.",
    no_data: "This machine reported nothing during this period.",
  },
};
