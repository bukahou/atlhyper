# 真的集群里用的小应用；程序先在外面编好（CGO_ENABLED=0）
FROM scratch
COPY shop /shop
USER 10001:10001
ENTRYPOINT ["/shop"]
