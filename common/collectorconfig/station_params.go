package collectorconfig

import (
	"regexp"
	"strings"
	"time"
)

// StationParams 与 ClickHouse 放在一起的那一个采集器：接应用发来的链路、日志、指标，抓入口与丢包的指标，
// 读各节点 kubelet 的用量，写进 ClickHouse。都要给，没有藏着的默认值
type StationParams struct {
	// ClusterName 写进每条数据的 cluster.name 与 k8s.cluster.name
	ClusterName string
	ClickHouse  ClickHouseParams
	Scrape      ScrapeParams
	Memory      MemoryParams
	Queue       QueueParams
	// Accounts 要账号才看得到状态的中间件；Scrape.Middleware 关着时用不到
	Accounts MiddlewareAccounts
	// InMemory 生成的配置只留在内存里，密码直接写在里面。写成文件的不给，配置里只写从哪里读
	InMemory bool
}

// ScrapeParams 主动去抓的几样，各自可以不抓。
// 不抓的那一样，只有它用到的接收、处理、扩展与管道一起不写：没有接收方的管道采集器拒绝启动
type ScrapeParams struct {
	Kubelet     bool // 各节点 kubelet 的 Pod、容器与存储卷用量
	Ingress     bool // 入口的请求数与耗时，认得出的几种都抓（见 ingressKinds）
	CiliumEnvoy bool // Ingress 开着时有用：其中 Cilium Gateway 的那一种抓不抓
	CiliumDrops bool // 丢包（Cilium 的 Hubble）
	Middleware  bool // 认得出的 TiDB、没有设密码的 Redis，与给了账号的几种自己的状态
}

// ClickHouseParams 数据写到哪里、留多久
type ClickHouseParams struct {
	Address  string // 主机:端口（原生协议）
	Database string
	// Username 要登录的 ClickHouse 才写；空的就是不带账号。
	Username string
	// Password 只有 InMemory 时给。写成文件的配置里写的是「从环境变量 CLICKHOUSE_PASSWORD 读」，采集器启动时自己读，密码不落在文件里
	Password string
	// Retention 链路、日志、指标各留多久。写进建表语句，过期的由 ClickHouse 自己删；表建好之后再改这里不起作用
	Retention time.Duration
}

// QueueParams 等着写进 ClickHouse 的队列
type QueueParams struct {
	Size      int // 最多排多少批：一批按 512 条链路或日志算，指标放宽到 4 倍（见 storeMetrics）。满了就挡住发送方；内存上限要跟着它放大
	Consumers int // 同时写的有几路
}

// minRetention 比这还短的多半是写错了单位
const minRetention = time.Hour

// databaseName ClickHouse 的库名：会进建库语句
var databaseName = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

func (p StationParams) Validate() error {
	var found problems
	if strings.TrimSpace(p.ClusterName) == "" {
		found.add("没有给集群名")
	}
	found.check(checkAddress("ClickHouse 的地址", p.ClickHouse.Address))
	if !databaseName.MatchString(p.ClickHouse.Database) {
		found.add("ClickHouse 的库名 %q 不对：只能有字母、数字与下划线，不能以数字开头", p.ClickHouse.Database)
	}
	if p.ClickHouse.Retention < minRetention {
		found.add("保留时长 %s 太短，至少 %s", p.ClickHouse.Retention, minRetention)
	}
	if !p.InMemory && (p.ClickHouse.Password != "" || len(usable(p.Accounts.List)) > 0 && p.Accounts.Dir == "") {
		found.add("配置要写成文件，密码不能写在里面")
	}
	found.check(p.Memory.check())
	if p.Queue.Size <= 0 || p.Queue.Consumers <= 0 {
		found.add("发送队列的长度（%d）与同时写的路数（%d）都要大于 0", p.Queue.Size, p.Queue.Consumers)
	}
	return found.join()
}
