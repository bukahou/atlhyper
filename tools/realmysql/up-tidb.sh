#!/usr/bin/env bash
# 在这台机器上起一个空的单机 TiDB 给测试用：只有 tidb-server 一个程序，数据放在内存里，用完连容器一起删。
# 账号密码是一眼看得出的占位，只给流水线里的这一台用。
#   tools/realmysql/up-tidb.sh <镜像>
#   tools/realmysql/up-tidb.sh          换一台空的，还用同一个镜像
# 起好之后，测试照这两个变量连它（类型名与 MySQL 是同一个）：
#   ATLHYPER_TEST_DB_TYPE=mysql
#   ATLHYPER_TEST_DB_DSN='root:test-only-password@tcp(127.0.0.1:4000)/mysql'
set -euo pipefail

name=atlhyper-realtidb
image="${1:-$(docker inspect --format '{{.Config.Image}}' "$name")}"
password=test-only-password
status=http://127.0.0.1:10080/status

# 镜像里没有客户端，密码在第一次启动时由它自己执行这一份设上。CHECK 约束它默认不管，要先打开，建表时写的才留得下
first="$(mktemp -d)/first.sql"
cat > "$first" <<SQL
ALTER USER 'root'@'%' IDENTIFIED BY '$password';
SET GLOBAL tidb_enable_check_constraint = ON;
SQL
chmod -R a+rX "$(dirname "$first")"

docker rm -f "$name" >/dev/null 2>&1 || true
docker run -d --name "$name" -p 127.0.0.1:4000:4000 -p 127.0.0.1:10080:10080 --tmpfs /tmp:rw,size=6g -v "$first:/first.sql:ro" "$image" \
  --store=unistore --path= --initialize-sql-file=/first.sql -L error

for _ in $(seq 90); do
  if curl -fsS "$status" 2>/dev/null; then
    exit 0
  fi
  sleep 1
done
docker logs --tail 60 "$name"
echo "等了 90 秒，TiDB 没有起来" >&2
exit 1
