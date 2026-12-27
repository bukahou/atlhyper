package tools

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/google/jsonschema-go/jsonschema"

	"AtlHyper/atlhyper_master_v2/ai/toolkit"
	"AtlHyper/atlhyper_master_v2/aiops"
	"AtlHyper/atlhyper_master_v2/serviceresolve"
	"AtlHyper/model_v3/cluster"
)

const maxAIOpsListSize = 50

type analyzeIncidentParams struct {
	IncidentID string `json:"incident_id" jsonschema:"事件 ID，如 inc-1737364200"`
}

type clusterRiskParams struct {
	TopN int `json:"top_n,omitempty" jsonschema:"返回风险最高的前 N 个实体（不填为 10）"`
}

type entityDetailParams struct {
	EntityType string `json:"entity_type" jsonschema:"实体类型"`
	EntityName string `json:"entity_name" jsonschema:"实体名称"`
	Namespace  string `json:"namespace,omitempty" jsonschema:"命名空间（Pod / Service / Ingress 需要；Node 不填）"`
	// Environment 只对 Service：说明与上限见 environmentProp
	Environment string `json:"environment,omitempty"`
}

func aiopsTools(d Deps) []*toolkit.Tool {
	listLimit := func(name string) func(*jsonschema.Schema) {
		return func(s *jsonschema.Schema) {
			s.Properties[name].Minimum = ptr(1.0)
			s.Properties[name].Maximum = ptr(float64(maxAIOpsListSize))
		}
	}
	return []*toolkit.Tool{
		toolkit.MustDefine(toolkit.Spec[analyzeIncidentParams]{
			Name: "analyze_incident",
			Refs: func(p analyzeIncidentParams) []toolkit.Ref { return incidentRef(p.IncidentID) },
			Description: "让 AI 快速看一眼指定的事件：最可能是什么、依据、还差什么没查。没有逐条查证，不是调查结论，引用时写明；要查证用别的工具去查。" +
				"这一轮里已经做过时直接给那一份（fromCache 为真），又开始了新的一轮才重新做；asOf 是按几点的情况写的，引用时写明。",
			Mentions:    []toolkit.Mention{{Tools: []string{"get_recent_incidents"}, Text: "事件 ID 从 %s 取。"}},
			Permission:  toolkit.PermAIAnalyze,
			Sensitivity: toolkit.S0Shape,     // 输出是模型写的摘要
			Effect:      toolkit.EffectWrite, // 会调用大模型（有费用）并写入分析报告
			Handler: func(ctx context.Context, _ string, p analyzeIncidentParams) (string, error) {
				result, err := d.SummarizeIncident(ctx, p.IncidentID)
				if err != nil {
					return "", fmt.Errorf("分析事件失败: %w", err)
				}
				return marshal(result)
			},
		}),
		toolkit.MustDefine(toolkit.Spec[clusterRiskParams]{
			Name:        "get_cluster_risk",
			Description: "集群当前的风险评分（0–100）与风险最高的实体。想知道「现在整体健康吗、哪里最可疑」时先用它。",
			Permission:  toolkit.PermAIOpsRead,
			Sensitivity: toolkit.S0Shape,
			Refine:      listLimit("top_n"),
			Handler: func(ctx context.Context, clusterID string, p clusterRiskParams) (string, error) {
				topN := orDefault(p.TopN, 10)
				hidden := hiddenOf(ctx)
				// 名单命名空间里的实体去掉后仍给满 topN（多取名单那几个命名空间可能占掉的位置）
				top := visibleEntityRisks(hidden, d.AIOps.GetEntityRisks(clusterID, "r_final", topN*2))
				if len(top) > topN {
					top = top[:topN]
				}
				return describeClusterRisk(d.AIOps.GetClusterRisk(clusterID), top), nil
			},
		}),
		recentIncidentsTool(d, listLimit),
		incidentsOverviewTool(d),
		incidentDetailTool(d),
		toolkit.MustDefine(toolkit.Spec[entityDetailParams]{
			Name: "get_entity_detail",
			Refs: func(p entityDetailParams) []toolkit.Ref { return kindRef(p.EntityType, p.Namespace, p.EntityName) },
			Description: "某个实体（Pod / Service / Node / Ingress）的风险详情：风险分数、异常指标、因果树（上下游的异常实体）、传播路径。" +
				"深挖某个实体为什么异常时用。",
			Permission:  toolkit.PermAIOpsRead,
			Sensitivity: toolkit.S0Shape,
			Refine: func(s *jsonschema.Schema) {
				s.Properties["entity_type"].Enum = []any{"pod", "service", "node", "ingress"}
				environmentProp(s)
			},
			Handler: func(ctx context.Context, clusterID string, p entityDetailParams) (string, error) {
				entityKey := entityKeyFor(p.EntityType, p.Namespace, p.EntityName)
				if p.EntityType == "service" && d.Snapshots != nil {
					// 引擎里 K8s Service 并到了链路名的实体上：给 K8s 名时换成那个实体（规则同 ClusterSnapshot.TracedName）
					snap, err := d.Snapshots.GetSnapshot(clusterID)
					if err != nil {
						return "", fmt.Errorf("读集群快照失败: %w", err)
					}
					if snap != nil {
						entityKey = serviceEntityKey(snap, p.Namespace, p.EntityName, p.Environment)
					}
				}
				detail := d.AIOps.GetEntityRisk(clusterID, entityKey)
				if detail == nil {
					return fmt.Sprintf("没有 %s 的风险数据（不在依赖图中，或没有异常数据）", aiops.DescribeEntity(entityKey)), nil
				}
				return describeEntityRisk(visibleEntityDetail(hiddenOf(ctx), detail)), nil
			},
		}),
	}
}

// serviceEntityKey 模型给的服务（链路里的命名空间与名字，或 K8s Service 的命名空间与名字）→ 服务实体键：
// 按 K8s 落点反查到链路里的服务身份（服务的命名空间可以与 K8s 命名空间不同）；给了环境用它，否则用反查认出的环境，
// 都没有时按这一轮这个服务的环境认（几个环境时按 K8s 落点认，认不准时不带环境）
func serviceEntityKey(snap *cluster.ClusterSnapshot, namespace, name, env string) string {
	id := serviceresolve.TracedIdentity{Namespace: namespace, Name: name}
	if traced, ok := serviceresolve.Of(snap).TracedIdentityOf(namespace, name); ok {
		id = traced
	}
	if env == "" {
		env = id.Env
	}
	if env != "" {
		return aiops.ServiceKey(id.Namespace, id.Name, env)
	}
	if snap.OTel == nil {
		return aiops.ServiceKey(id.Namespace, id.Name, "")
	}
	return aiops.ServiceKeyIndexOf(snap.OTel).ResolveAt(id.Namespace, id.Name, namespace).Key()
}

// entityKeyFor 模型给的类型 / 命名空间 / 名称 → 实体键。命名空间级对象没给命名空间时按 default 查
func entityKeyFor(entityType, namespace, name string) string {
	if namespace == "" && entityType != "node" && entityType != "service" {
		namespace = "default"
	}
	return aiops.EntityKey(namespace, entityType, name) // 服务没给命名空间：按不报命名空间的服务的占位（EntityKey 给）
}

// 风险相关的两个工具给模型的结果按「能直接写进正文」的说法写：对象是「类型 名字」，指标、关系、等级都用叫法（aiops 的显示名），
// 分数换成百分制，时间是带 Z 的 UTC。实体键只在实体详情的第一行注明「调工具时用」，别处不出现，免得被抄进正文

// riskText 风险分（百分制）与等级
func riskText(rFinal float64, level string) string {
	return fmt.Sprintf("风险分 %s（%s）", riskPoints(rFinal), aiops.RiskLevelLabel(level))
}

// riskPoints 风险分换成百分制的写法：1 分以上取整；不足 1 分的非零值保留一位有效数字（0.004 → 0.4），不写成 0
func riskPoints(r float64) string {
	p := r * 100
	if p <= 0 || p >= 1 {
		return strconv.FormatFloat(math.Round(p), 'f', 0, 64)
	}
	return strconv.FormatFloat(p, 'f', min(int(math.Ceil(-math.Log10(p))), 6), 64)
}

// increasePoints 传播让风险分高了多少（百分制）：一位小数；不到 0.05 的非零值按 riskPoints 保留有效数字
func increasePoints(c float64) string {
	if p := c * 100; p > 0 && p < 0.05 {
		return riskPoints(c)
	}
	return strconv.FormatFloat(c*100, 'f', 1, 64)
}

// describeEntityRisk 一个实体的风险详情：对象、风险分、异常的指标、依赖图上下游、风险从哪传过来
func describeEntityRisk(detail *aiops.EntityRiskDetail) string {
	var b strings.Builder
	fmt.Fprintf(&b, "对象：%s（调工具时用的实体键：%s）\n", aiops.DescribeEntity(detail.EntityKey), detail.EntityKey)
	fmt.Fprintf(&b, "%s\n", riskText(detail.RFinal, detail.RiskLevel))
	writeAnomalies(&b, "", detail.Metrics)
	if len(detail.CausalTree) > 0 {
		b.WriteString("依赖图上下游：\n")
		for _, n := range detail.CausalTree {
			writeCausalNode(&b, "", n)
		}
	}
	if len(detail.Propagation) > 0 {
		// 「让风险分高了多少」是评分算出来的净增加（各条之和 = 最终分 − 自身分），⛔ 不是依赖的分乘边权
		b.WriteString("风险从哪传过来（依赖本身的风险分，以及它让这一方的风险分高了多少）：\n")
		for _, p := range detail.Propagation {
			fmt.Fprintf(&b, "- %s → %s（关系：%s）：%s 的风险分 %s，让 %s 的风险分高了 %s\n", aiops.DescribeEntity(p.From), aiops.DescribeEntity(p.To),
				aiops.EdgeLabel(p.EdgeType), aiops.DescribeEntity(p.From), riskPoints(p.DependencyRisk), aiops.DescribeEntity(p.To), increasePoints(p.Contribution))
		}
	}
	return strings.TrimRight(b.String(), "\n")
}

// writeAnomalies 异常的指标，一条一行（没有异常时不写）
func writeAnomalies(b *strings.Builder, indent string, metrics []*aiops.AnomalyResult) {
	var lines []string
	for _, m := range metrics {
		if m.IsAnomaly {
			lines = append(lines, aiops.DescribeAnomalyForModel(m))
		}
	}
	if len(lines) == 0 {
		return
	}
	b.WriteString(indent + "异常：\n")
	for _, l := range lines {
		b.WriteString(indent + "- " + l + "\n")
	}
}

// writeCausalNode 因果树的一个节点与它往外的几层
func writeCausalNode(b *strings.Builder, indent string, n *aiops.CausalTreeNode) {
	fmt.Fprintf(b, "%s- %s（关系：%s）%s · 风险分 %s\n", indent, aiops.DirectionLabel(n.Direction), aiops.EdgeLabel(n.EdgeType),
		aiops.DescribeEntity(n.EntityKey), riskPoints(n.RFinal))
	writeAnomalies(b, indent+"  ", n.Metrics)
	for _, c := range n.Children {
		writeCausalNode(b, indent+"  ", c)
	}
}

// describeClusterRisk 集群风险与风险最高的几个实体
func describeClusterRisk(cluster *aiops.ClusterRisk, top []*aiops.EntityRisk) string {
	var b strings.Builder
	if cluster != nil {
		fmt.Fprintf(&b, "集群风险分 %.0f（%s）；共 %d 个实体，有异常的 %d 个\n", cluster.Risk, aiops.RiskLevelLabel(cluster.Level), cluster.TotalEntities, cluster.AnomalyCount)
	} else {
		b.WriteString("集群风险分：还没有算出来\n")
	}
	if len(top) == 0 {
		b.WriteString("没有有风险的实体")
		return b.String()
	}
	fmt.Fprintf(&b, "风险最高的 %d 个实体：\n", len(top))
	for i, r := range top {
		fmt.Fprintf(&b, "%d. %s · %s", i+1, aiops.DescribeEntity(r.EntityKey), riskText(r.RFinal, r.RiskLevel))
		if r.FirstAnomaly > 0 {
			fmt.Fprintf(&b, " · 首次异常 %s", time.Unix(r.FirstAnomaly, 0).UTC().Format(time.RFC3339))
		}
		for _, sig := range r.Signals {
			fmt.Fprintf(&b, "\n   - %s", sig.ForModel())
		}
		b.WriteString("\n")
	}
	return strings.TrimRight(b.String(), "\n")
}

func marshal(v any) (string, error) {
	data, err := json.Marshal(v)
	if err != nil {
		return "", fmt.Errorf("结果序列化失败: %w", err)
	}
	return string(data), nil
}

func orDefault(v, def int) int {
	if v == 0 {
		return def
	}
	return v
}
