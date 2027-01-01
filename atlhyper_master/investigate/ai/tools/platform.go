package tools

import (
	"context"
	"encoding/json"
	"strings"
	"time"

	"AtlHyper/atlhyper_master/detect/platformhealth"
	"AtlHyper/atlhyper_master/investigate/ai/toolkit"
	"AtlHyper/atlhyper_master/shared/model"
)

// PlatformReader 基础设施页「集群底层」那一块（platformhealth.Service 满足）
type PlatformReader interface {
	PlatformHealth(ctx context.Context, clusterID string) model.PlatformHealth
}

type queryPlatformParams struct{}

// platformForModel 集群底层的四行，写成话
type platformForModel struct {
	CheckedAt *string               `json:"checkedAt"` // 最近一轮检查的时刻（UTC）；还没有为 null
	FromNode  string                `json:"fromNode"`
	Rows      []platformRowForModel `json:"rows"`
	// PacketDrops 没有采集丢包时不给
	PacketDrops *platformDropsForModel `json:"packetDrops,omitempty"`
}

type platformDropsForModel struct {
	Status model.Tone            `json:"status"`
	Text   string                `json:"text"`
	Nodes  []nodeDropsOfOneCause `json:"nodes"`
}

type nodeDropsOfOneCause struct {
	Node      string   `json:"node"`
	Reason    string   `json:"reason"`
	Raw       []string `json:"rawReasons,omitempty"` // 网络插件自己的写法
	Protocols []string `json:"protocols"`
	Count     int64    `json:"count"`
	Usual     *int64   `json:"usual"`
	More      bool     `json:"moreThanUsual"`
}

type platformRowForModel struct {
	What       string     `json:"what"`
	Status     model.Tone `json:"status"`
	Text       string     `json:"text"`
	Subject    string     `json:"subject,omitempty"`
	IncidentID string     `json:"incidentId,omitempty"`
}

// platformTool 集群底层：节点之间、磁盘写入、etcd、集群 DNS（与基础设施页同一份判断）
func platformTool(d Deps) *toolkit.Tool {
	return toolkit.MustDefine(toolkit.Spec[queryPlatformParams]{
		Name: "query_platform",
		Description: "集群底层正不正常，与基础设施页「集群底层」同一份判断，固定四行：节点之间（别的节点上的 Pod 连不连得上、节点本身通不通）、磁盘写入（哪台的哪块盘最慢：看刷写平均，即把数据真正落盘要多久，最近 1 分钟；没有这个数时看写入平均，最近 5 分钟，卡住时它不一定跟着慢）、" +
			"etcd（每个 API server 背后的 etcd 答不答、多慢；k3s 不用 etcd 时这一行是 datastore，集群数据库，默认是 SQLite，⛔ 不要叫它 etcd）、集群 DNS（每个 DNS 的 Pod 答不答）。" +
			"status：ok 正常 / warn 留意（刚不正常、还没到算出事的轮数，或已经算在别处）/ crit 出事 / unknown 不知道（没有权限、没有能试连的 Pod、上报它的 Station 或 v3 的 Agent 版本较旧等，不等于正常）；" +
			"text 是说的话，时刻是 UTC；subject 是出事的对象，incidentId 是它没关闭的事件。" +
			"packetDrops 是各节点的网络层丢的包：count 最近 10 分钟几个，usual 平时 10 分钟里多在几个以内（null 还不知道）。平时也一直有少量丢包，只有 moreThanUsual 为真的才值得看；" +
			"它说得出哪台、为什么，说不出是谁发给谁；没有这一项 = 这个集群没有采集丢包，不等于没丢。" +
			"检查从 fromNode 这一台往外看：它和别的节点之间不通看得到，另外两台之间不通看不到。" +
			"很多服务一起连不上、一批入口同时打不开、节点看着都正常却到处超时的时候，先用它看是不是底层坏了、是哪台。",
		Permission:  toolkit.PermMetricsRead,
		Sensitivity: toolkit.S0Shape,
		Handler: func(ctx context.Context, clusterID string, _ queryPlatformParams) (string, error) {
			if d.Platform == nil {
				return "", errNotWired("集群底层")
			}
			view := d.Platform.PlatformHealth(ctx, clusterID)
			out := platformForModel{CheckedAt: view.CheckedAt, FromNode: view.FromNode}
			for _, row := range view.Rows {
				out.Rows = append(out.Rows, platformRowForModel{What: platformhealth.RowName(row.Key), Status: row.Tone,
					Text: platformhealth.RowText(row, time.UTC), Subject: row.Subject, IncidentID: row.IncidentID})
			}
			out.PacketDrops = dropsForModel(view.Drops)
			raw, err := json.Marshal(out)
			return string(raw), err
		},
	})
}

func dropsForModel(drops *model.PlatformDrops) *platformDropsForModel {
	if drops == nil {
		return nil
	}
	lines := make([]string, len(drops.Lines))
	for i, line := range drops.Lines {
		lines[i] = platformhealth.PhraseText(line, time.UTC)
	}
	out := &platformDropsForModel{Status: drops.Tone, Text: strings.Join(lines, "；"), Nodes: []nodeDropsOfOneCause{}}
	for _, item := range drops.Items {
		out.Nodes = append(out.Nodes, nodeDropsOfOneCause{Node: item.Node, Reason: platformhealth.DropReasonText(item.Reason), Raw: item.Raw, Protocols: item.Protocols, Count: item.Count, Usual: item.Usual, More: item.More})
	}
	return out
}
