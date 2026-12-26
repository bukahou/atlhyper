/**
 * 服务详情「剖析」页签的英文文案。形状与 ui-profiles-zh.ts 相同。
 */
import type { profilesZh } from "./ui-profiles-zh";

export const profilesEn: typeof profilesZh = {
  tab: "Profiles",
  capture: "Capture profile",
  kinds: { cpu: "CPU time", heap: "What uses memory", goroutine: "Where goroutines wait" },
  kindShort: { cpu: "CPU", heap: "heap", goroutine: "goroutine" },
  flameTitle: { cpu: "Where CPU time goes", heap: "What uses memory", goroutine: "Where goroutines wait" },
  topTitle: { cpu: "Largest shares", heap: "Largest shares", goroutine: "Most common waits" },
  topCols: { what: "Function", whatBlocked: "Waiting in", value: "Share" },
  capturedBy: "{time} · {pod} · {who}",
  capturedFor: "captured for {s} s",
  byPlan: "suggested by AtlHyper, plan {id}",
  legend: { own: "Your code", lib: "Libraries and runtime", blocked: "Waiting", hint: "Callers are on top, wider means more. Hover to see numbers." },
  other: "Other",
  share: "of total",
  labels: {
    "profile.idle_conns": "Idle connections waiting for the next request",
    "profile.runtime_bg": "Runtime background work",
    "profile.telemetry": "Sending traces and metrics",
  },
  notes: {
    "profile.blocked_on_db": "{count} {count|goroutine is|goroutines are} waiting on database calls ({pct}%).",
    "profile.blocked_most": "Most common wait: {function}, {count} {count|goroutine|goroutines} ({pct}%).",
    "profile.top_own": "The largest share is your own code: {function} ({pct}%).",
    "profile.top_lib": "The largest share is library code: {function} ({pct}%). Your own code isn’t the main part.",
  },
  listFailed: "Couldn’t load earlier profiles",
  noneYet: "No profiles of this service yet.",
  lockedLine: "Profile results and flame graphs show function names and code structure. {lock}.",
  history: "Earlier profiles",
  historyAside: "Kept for 30 days",
  units: { goroutines: "{n}", bytes: "{n}", nanoseconds: "{n}" },
  notInstrumented: "This service can’t be profiled",
  reasons: {
    no_pods: "Can’t tell which Pods belong to this service: traces from the last 7 days don’t name its Deployment, and there is no Kubernetes Service or workload with the same name.",
    no_pprof_port: "This service’s Pods don’t expose a profiling port.",
  },
  howTo: "In a Go service, import net/http/pprof, serve /debug/pprof/ on its own port, and name that container port {port}. If the namespace restricts inbound traffic with a NetworkPolicy, allow AtlHyper’s Station on that port.",
  modal: {
    title: "Capture profile",
    pod: "Pod",
    kind: "Kind",
    seconds: "Duration",
    secondsN: "{n} s",
    what: "What happens: the Station connects to this Pod’s profiling port and reads one profile. The service keeps running. A CPU profile adds a little overhead while it runs.",
    submit: "Capture",
    running: "Capturing…",
    failed: "Not captured: {reason}",
    reasonsFailed: {
      invalid_params: "this Pod can’t be profiled, or the parameters are wrong",
      upstream_unavailable: "the profiling port is unreachable or timed out",
    },
    done: "Profile captured",
  },
};
