#!/bin/bash
# Pod 要停时由 K8s 在 ClickHouse 的容器里起：把内存里的数据写到盘上。它做完了，ClickHouse 才会收到停的信号。
# 新到的监控数据先放在内存表（Buffer）里，24.8 停的时候不会自己写到盘上（26.8 会）。
#
# ⛔ 不能放在别的容器的停前钩子里：ClickHouse 只等采集器退出，不等别的容器的钩子做完。
# 采集器正同时在退出，手里的还在往里写。它最后才关健康检查的口：连不上了，就是写完了。

for ((waited = 0; waited < 40; waited++)); do
  (: </dev/tcp/127.0.0.1/13133) 2>/dev/null || break
  sleep 1
done

tables=$(clickhouse-client --query "SELECT concat(database, '.', name) FROM system.tables WHERE engine = 'Buffer'") || exit 1
failed=0
for table in $tables; do
  clickhouse-client --query "OPTIMIZE TABLE $table" || failed=1 # 对内存表来说就是写到盘上
done
exit $failed
