// Package collectorconfig 生成官方采集器（OpenTelemetry Collector contrib）的配置文件。
//
// 对外只有 Render：给一份 Params，得到配置文件的内容。部署时在采集器启动之前生成一次，参数变了重新生成。
// 一个部署位置一种角色（Role）：同一个采集器程序放在不同的位置，接的数据不同，配置也不同。
package collectorconfig

import (
	"errors"
	"fmt"
	"net"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// Role 采集器放在哪里、管哪些数据
type Role string

// RoleStation 与 ClickHouse 放在一起的那一个：接应用发来的链路、日志、指标，抓入口与丢包的指标，读各节点 kubelet 的用量，写进 ClickHouse
const RoleStation Role = "station"

// Params 生成一份配置要的全部参数。都要给，没有藏着的默认值
type Params struct {
	Role Role
	// ClusterName 写进每条数据的 cluster.name
	ClusterName string
	ClickHouse  ClickHouseParams
	Scrape      ScrapeParams
	Memory      MemoryParams
	Queue       QueueParams
}

// ScrapeParams 主动去抓的三样，各自可以不抓。
// 不抓的那一样，只有它用到的接收、处理、扩展与管道一起不写：没有接收方的管道采集器拒绝启动
type ScrapeParams struct {
	Kubelet     bool // 各节点 kubelet 的 Pod、容器与存储卷用量
	CiliumEnvoy bool // 入口的请求数与耗时（Cilium Gateway 底下的 Envoy）
	CiliumDrops bool // 丢包（Cilium 的 Hubble）
}

// ClickHouseParams 数据写到哪里、留多久
type ClickHouseParams struct {
	Address  string // 主机:端口（原生协议）
	Database string
	// Username 要登录的 ClickHouse 才写；空的就是不带账号。
	// 密码不在参数里：配置里只写「从环境变量 CLICKHOUSE_PASSWORD 读」，采集器启动时自己读，不落在文件里
	Username string
	// Retention 链路、日志、指标各留多久。写进建表语句，过期的由 ClickHouse 自己删；表建好之后再改这里不起作用
	Retention time.Duration
}

// MemoryParams 采集器自己限的内存，要比容器的上限低：到了先拒收、让发送方重试，而不是被系统终止、丢掉手里全部的数据
type MemoryParams struct {
	LimitMiB      int
	SpikeLimitMiB int // 两次检查之间最多可能涨多少；到 LimitMiB 减去它时开始拒收
}

// QueueParams 等着写进 ClickHouse 的队列
type QueueParams struct {
	Size      int // 最多排多少批。太小时 ClickHouse 一卡就开始丢；内存上限要跟着它放大
	Consumers int // 同时写的有几路
}

// minRetention 比这还短的多半是写错了单位
const minRetention = time.Hour

// databaseName ClickHouse 的库名：会进建库语句
var databaseName = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

// Validate 核对各个参数，把不对的一次说全
func (p Params) Validate() error {
	var problems []error
	fail := func(format string, args ...any) { problems = append(problems, fmt.Errorf(format, args...)) }

	if _, known := layouts[p.Role]; !known {
		fail("角色 %q 不认识，现在有：%s", p.Role, strings.Join(roleNames(), "、"))
	}
	if strings.TrimSpace(p.ClusterName) == "" {
		fail("没有给集群名")
	}
	if err := checkAddress(p.ClickHouse.Address); err != nil {
		problems = append(problems, err)
	}
	if !databaseName.MatchString(p.ClickHouse.Database) {
		fail("ClickHouse 的库名 %q 不对：只能有字母、数字与下划线，不能以数字开头", p.ClickHouse.Database)
	}
	if p.ClickHouse.Retention < minRetention {
		fail("保留时长 %s 太短，至少 %s", p.ClickHouse.Retention, minRetention)
	}
	if p.Memory.LimitMiB <= 0 || p.Memory.SpikeLimitMiB <= 0 || p.Memory.SpikeLimitMiB >= p.Memory.LimitMiB {
		fail("内存上限（%d MiB）与突增余量（%d MiB）都要大于 0，余量要小于上限", p.Memory.LimitMiB, p.Memory.SpikeLimitMiB)
	}
	if p.Queue.Size <= 0 || p.Queue.Consumers <= 0 {
		fail("发送队列的长度（%d）与同时写的路数（%d）都要大于 0", p.Queue.Size, p.Queue.Consumers)
	}
	return errors.Join(problems...)
}

func checkAddress(address string) error {
	host, port, err := net.SplitHostPort(address)
	if err != nil || host == "" {
		return fmt.Errorf("ClickHouse 的地址 %q 不对，要写成 主机:端口", address)
	}
	if n, err := strconv.Atoi(port); err != nil || n < 1 || n > 65535 {
		return fmt.Errorf("ClickHouse 的地址 %q 里端口不对", address)
	}
	return nil
}
