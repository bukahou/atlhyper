package tools

import (
	"context"
	"encoding/json"
	"strings"

	"AtlHyper/atlhyper_master/investigate/ai/toolkit"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model_v3/cluster"
)

// EnvironmentReader 环境体检页那一份判断（envcheck.Service 满足；GET /api/v2/environment 走的同一个函数）；
// view 先把快照换一份再判，nil = 原样
type EnvironmentReader interface {
	CheckAs(ctx context.Context, clusterID string, view func(*cluster.ClusterSnapshot) *cluster.ClusterSnapshot) (*model.EnvironmentCheck, error)
}

type queryEnvironmentParams struct{}

// environmentCodePrefix 每个说法代码共有的开头，交给模型时去掉
const environmentCodePrefix = "environment."

// environmentForModel 与页面同一份判断：说法是代码加参数，页面上的句子由页面按语言写
type environmentForModel struct {
	CheckedAt  *string                   `json:"checkedAt"` // 按哪一刻的快照判的（UTC）；还没有快照为 null
	Summary    environmentSaid           `json:"summary"`
	Recognised []environmentSaid         `json:"recognised"`
	Todo       []environmentItemForModel `json:"todo"`
	Attention  []environmentItemForModel `json:"attention"`
	Fine       []environmentRowForModel  `json:"fine"`
	Absent     []environmentRowForModel  `json:"absent"`
	Unknown    []environmentRowForModel  `json:"unknown"`
}

type environmentSaid struct {
	Code   string         `json:"code"`
	Params map[string]any `json:"params,omitempty"`
}

type environmentItemForModel struct {
	What    string                  `json:"what"`
	State   environmentSaid         `json:"state"`
	Why     environmentSaid         `json:"why"`
	How     *environmentHowForModel `json:"how,omitempty"`
	Missing string                  `json:"missing,omitempty"`
}

type environmentHowForModel struct {
	Kind  string   `json:"kind"`
	Code  string   `json:"code,omitempty"`
	Hosts []string `json:"hosts,omitempty"`
}

type environmentRowForModel struct {
	What string          `json:"what"`
	Text environmentSaid `json:"text"`
}

// environmentTool 环境体检：哪样数据到没到、为什么、怎么开（与「环境体检」页同一份判断）
func environmentTool(d Deps) *toolkit.Tool {
	return toolkit.MustDefine(toolkit.Spec[queryEnvironmentParams]{
		Name: "query_environment",
		Description: "这个集群是什么样、哪些监控数据收得到，与「环境体检」页同一份判断。" +
			"recognised 是认出了什么（版本、几台机器、哪种入口、网格、网络插件、有没有 Argo CD）；" +
			"todo 是数据没收到、要人做一步的；attention 是要留意的（采样、日志收了两遍、P95 是估的、存储要满……）；" +
			"fine 都正常；absent 这个环境里本来就没有，不用管；unknown 现在还说不出来，⛔ 不等于正常，也不等于没有。" +
			"每一样：what 是哪样数据，state 是现在怎样，why 是为什么，missing 是缺了它影响什么；code 是说法的代码（英文，照字面理解），params 是代码里用到的数和名字，名字最多列几个，count 是一共几个。" +
			"how 是怎么开：command 在终端里跑，setting 改安装包里那一项的值，argument 给入口加的启动参数，env 写进应用的环境变量，confirm_outside 要人从外面打开那几个域名试一次，link 只有说明；code 是能复制的那一行，要照抄，⛔ 不要改写。" +
			"某样数据查不到、是空的、数对不上的时候，先用它看是不是本来就没有收，再下「没有异常」的结论。只读：它不会替人打开什么。",
		Permission:  toolkit.PermClusterRead,
		Sensitivity: toolkit.S0Shape,
		Handler: func(ctx context.Context, clusterID string, _ queryEnvironmentParams) (string, error) {
			if d.Environment == nil {
				return "", errNotWired("环境体检")
			}
			check, err := d.Environment.CheckAs(ctx, clusterID, withoutTestTools(ctx))
			if err != nil {
				return "", err
			}
			raw, err := json.Marshal(environmentWords(check))
			return string(raw), err
		},
	})
}

// withoutTestTools 名单命名空间里的对象先从快照里拿掉；名单为空时不用换
func withoutTestTools(ctx context.Context) func(*cluster.ClusterSnapshot) *cluster.ClusterSnapshot {
	hidden := hiddenOf(ctx)
	if hidden.IsEmpty() {
		return nil
	}
	return func(snap *cluster.ClusterSnapshot) *cluster.ClusterSnapshot {
		seen, _ := toolkit.HideTestToolsIn(snap, hidden)
		return seen
	}
}

func environmentWords(check *model.EnvironmentCheck) environmentForModel {
	out := environmentForModel{CheckedAt: check.CheckedAt, Summary: environmentPhrase(check.Summary), Recognised: []environmentSaid{},
		Todo: environmentItems(check.Todo), Attention: environmentItems(check.Attention),
		Fine: environmentRows(check.Fine), Absent: environmentRows(check.Absent), Unknown: environmentRows(check.Unknown)}
	for _, tag := range check.Tags {
		out.Recognised = append(out.Recognised, environmentPhrase(tag))
	}
	return out
}

func environmentPhrase(p model.Phrase) environmentSaid {
	return environmentSaid{Code: strings.TrimPrefix(p.Code, environmentCodePrefix), Params: p.Params}
}

func environmentItems(items []model.EnvironmentItem) []environmentItemForModel {
	out := make([]environmentItemForModel, 0, len(items))
	for _, it := range items {
		row := environmentItemForModel{What: it.Key, State: environmentPhrase(it.Tag), Why: environmentPhrase(it.Why)}
		if it.How != nil {
			row.How = &environmentHowForModel{Kind: it.How.Kind, Code: it.How.Code, Hosts: it.How.Hosts}
		}
		if it.Missing != nil {
			row.Missing = environmentPhrase(*it.Missing).Code
		}
		out = append(out, row)
	}
	return out
}

func environmentRows(rows []model.EnvironmentRow) []environmentRowForModel {
	out := make([]environmentRowForModel, 0, len(rows))
	for _, row := range rows {
		out = append(out, environmentRowForModel{What: row.Key, Text: environmentPhrase(row.Text)})
	}
	return out
}
