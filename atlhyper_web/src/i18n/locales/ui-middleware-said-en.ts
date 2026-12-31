/** Wording for a database or cache in trouble; same shape as ui-middleware-said-zh.ts */
import type { middlewareSaidZh } from "./ui-middleware-said-zh";

export const middlewareSaidEn: typeof middlewareSaidZh = {
  titled: "{system}: {problem}",
  unknown: "something is wrong",
  problems: {
    memory_full: "memory almost full",
    connections_full: "connections almost full",
    connections_rejected: "out of connections, new ones were refused",
    link_down: "replication is broken",
    lagging: "a replica is far behind",
    unreachable: "cannot be reached any more",
    stores_down: "a storage node is gone",
    stores_disconnected: "a storage node is not responding",
    low_space: "a storage node is low on space",
    replicas_missing: "some data is short of replicas",
    evicting: "evicting far more than usual",
  },
  notes: {
    memory_full: "{pod} uses {n}, {pct}% of its {limit} limit; it does not evict old keys, so writes will fail once it is full",
    connections_full: "{pod} has {n} {n|connection|connections}, {pct}% of its limit of {limit}",
    connections_rejected: "{pod} refused {n} {n|connection|connections} in the last 10 minutes",
    link_down: "{pod} gets no data from the primary",
    lagging: "{pod} is {n} behind",
    unreachable: "{pod} could be reached before",
    stores_down: "{n} storage {n|node|nodes}",
    stores_disconnected: "{n} storage {n|node|nodes}",
    low_space: "{n} storage {n|node|nodes}",
    replicas_missing: "{n} {n|piece|pieces} of data",
    evicting: "{pod} evicts {n} {n|key|keys} a minute; {limit} in its usual busiest hours",
  },
  silent: "{pod} has had no data from the primary for {seconds} {seconds|second|seconds}",
  several: " ({n} {n|instance|instances} like this)",
  also: "also {problem}: {note}",
};
