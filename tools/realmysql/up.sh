#!/usr/bin/env bash
# 在这台机器上起一个空的 MySQL 给测试用：数据放在内存里、不写二进制日志、提交时不等落盘，用完连容器一起删。
# 账号密码是一眼看得出的占位，只给流水线里的这一台用。
#   tools/realmysql/up.sh <镜像> [听在这台机器的哪个地址，默认只有本机连得上]
# 起好之后，测试照这两个变量连它：
#   ATLHYPER_TEST_DB_TYPE=mysql
#   ATLHYPER_TEST_DB_DSN='root:test-only-password@tcp(127.0.0.1:3306)/mysql'
set -euo pipefail

image="$1"
listen="${2:-127.0.0.1}"
name=atlhyper-realmysql
password=test-only-password

docker rm -f "$name" >/dev/null 2>&1 || true
docker run -d --name "$name" -p "$listen:3306:3306" --tmpfs /var/lib/mysql:rw,size=6g -e MYSQL_ROOT_PASSWORD="$password" "$image" \
  --skip-log-bin --innodb-flush-log-at-trx-commit=0 --innodb-doublewrite=OFF --max-connections=500

# 第一次启动时先起一个不听端口的去建账号，再起真的：走端口问得通才是好了
for _ in $(seq 90); do
  if docker exec "$name" mysql -h127.0.0.1 -uroot -p"$password" -Nse 'SELECT VERSION()' 2>/dev/null; then
    exit 0
  fi
  sleep 1
done
docker logs --tail 60 "$name"
echo "等了 90 秒，MySQL 没有起来" >&2
exit 1
