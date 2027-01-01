// atlhyper_master_v2/aiops/enricher/platform_context.go
// 集群底层（节点之间、磁盘写入、etcd、集群 DNS）进调查上下文：节点与入口的事件带上最近一次判断的四行与各节点的丢包；
// 底层出事带出的一组，写明节点那一起出的是什么问题
package investigation

import (
	"context"
	"fmt"
	"strings"
	"time"

	"AtlHyper/atlhyper_master/detect/aiops/cogroup"
	"AtlHyper/atlhyper_master/detect/aiops/incident"
	"AtlHyper/atlhyper_master/detect/platformhealth"
	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/store/database"
)

// PlatformHealthReader 集群底层正不正常（platformhealth.Service 满足）
type PlatformHealthReader interface {
	PlatformHealth(ctx context.Context, clusterID string) model.PlatformHealth
}

// SetPlatformHealth 接上集群底层的判断：节点与入口的事件，上下文里带上那四行
func (e *Enricher) SetPlatformHealth(r PlatformHealthReader) { e.platform = r }

// platformEvidence 集群底层进上下文的两处
type platformEvidence struct {
	// view 节点、入口的事件：最近一次判断；其余事件为 nil
	view *model.PlatformHealth
	// groupCause 这一起在底层出事的节点组里：节点那一起出的是什么问题；不是为空串
	groupCause string
}

func (e *Enricher) collectPlatform(ctx context.Context, inc *database.AIOpsIncident, group []*database.AIOpsIncident) platformEvidence {
	var out platformEvidence
	if e.platform != nil && aboutPlatform(inc) {
		view := e.platform.PlatformHealth(ctx, inc.ClusterID)
		out.view = &view
	}
	if inc.CoGroupID == "" || !cogroup.IsNodeRule(inc.CoGroupRule) || len(group) < 2 {
		return out
	}
	signals, err := e.incidentRepo.GetSignals(ctx, inc.CoGroupID)
	if err != nil {
		log.Warn("读节点那一起的证据失败，组的说明按节点不就绪写", "incident", inc.ID, "group", inc.CoGroupID, "err", err)
		return out
	}
	for _, evidence := range incident.BuildEvidence(signals) { // 按最高分从高到低：第一条是它的主证据
		if aiops.IsPlatformSignal(evidence.Signal) {
			out.groupCause = aiops.ProblemLabel(evidence.Signal, evidence.Reason)
		}
		break
	}
	return out
}

// aboutPlatform 节点的事件、从外面打不开的入口、归到节点那一组的，要看集群底层
func aboutPlatform(inc *database.AIOpsIncident) bool {
	_, kind, _ := aiops.SplitEntityKey(inc.Subject)
	return kind == "node" || kind == "ingress" || cogroup.IsNodeRule(inc.CoGroupRule) ||
		(inc.Source == database.IncidentSourceDetector && model.DetectorKey(inc.DetectorKey) == model.DetectorProbeUnreachable)
}

// describe 「集群底层现在怎样」一节的正文；不带这一节时为空串
func (p platformEvidence) describe(location *time.Location) string {
	if p.view == nil {
		return ""
	}
	if location == nil {
		location = time.UTC
	}
	var b strings.Builder
	b.WriteString("这是读上下文时最近一次的检查，不一定是事件开始时的样子")
	if p.view.FromNode != "" {
		fmt.Fprintf(&b, "；从 Station 所在的 %s 往外看，另外两台节点之间不通看不到", p.view.FromNode)
	}
	b.WriteString("：\n")
	for _, row := range p.view.Rows {
		fmt.Fprintf(&b, "- %s：%s，%s\n", platformhealth.RowName(row.Key), platformhealth.ToneText(row.Tone), platformhealth.RowText(row, location))
	}
	describeDrops(&b, p.view.Drops, location)
	return strings.TrimSuffix(b.String(), "\n")
}

// describeDrops 丢包：比平时多的带上协议，并写明它答不了什么；没有采集时不写
func describeDrops(b *strings.Builder, drops *model.PlatformDrops, location *time.Location) {
	if drops == nil {
		return
	}
	lines := make([]string, len(drops.Lines))
	for i, line := range drops.Lines {
		lines[i] = platformhealth.PhraseText(line, location)
		if i < len(drops.Items) && drops.Items[i].More && len(drops.Items[i].Protocols) > 0 {
			lines[i] += "（" + strings.Join(drops.Items[i].Protocols, "、") + "）"
		}
	}
	fmt.Fprintf(b, "- 丢包：%s，%s", platformhealth.ToneText(drops.Tone), strings.Join(lines, "；"))
	if drops.Tone == model.ToneWarn {
		b.WriteString("。这是各节点的网络层自己数的，说得出哪台、为什么，说不出是谁发给谁；平时也一直有少量丢包，没列的不用当线索")
	}
	b.WriteString("\n")
}

// describePlatformGroup 「一台节点出事时一起出的几起」：节点那一起出的是集群底层的问题
func describePlatformGroup(inc *database.AIOpsIncident, rows []*database.AIOpsIncident, cause string) string {
	node, _ := cogroup.NodeOf(inc.CoGroupRule)
	var b strings.Builder
	fmt.Fprintf(&b, "节点 %s 出了事（%s）：下面 %d 起事件归成一组（节点自己那一起、同一时刻出事的别的节点、对象在这台节点上的，与同时从外面打不开的入口）：\n", node, cause, len(rows))
	for _, row := range rows {
		fmt.Fprintf(&b, "- %s：对象 %s，%s 开立\n", row.ID, aiops.DescribeEntity(row.Subject), stamp(row.CreatedAt))
	}
	if inc.ID == inc.CoGroupID {
		b.WriteString("这一起是代表（节点自己那一起）：这一组只自动调查这一次。请从这台节点的底层找原因（见「集群底层现在怎样」一节与这一起的证据），不要逐个去查各对象。")
	} else {
		fmt.Fprintf(&b, "这一组的代表是 %s（节点自己那一起，自动调查在它那里）；这一次是人点的调查，同样请先看那台节点。", inc.CoGroupID)
	}
	return b.String()
}
