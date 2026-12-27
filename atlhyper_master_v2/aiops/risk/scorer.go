// atlhyper_master_v2/aiops/risk/scorer.go
// 三阶段风险评分流水线
package risk

import (
	"sort"
	"sync"
	"time"

	"AtlHyper/atlhyper_master_v2/aiops"
)

// Scorer 风险评分引擎
type Scorer struct {
	config       *RiskConfig
	mu           sync.RWMutex
	results      map[string]*aiops.ClusterRisk           // clusterID -> ClusterRisk
	entityMap    map[string]map[string]*aiops.EntityRisk // clusterID -> entityKey -> EntityRisk
	propagations map[string][]*aiops.PropagationPath     // clusterID -> propagation paths
	firstAnomaly map[string]map[string]int64             // clusterID -> entityKey -> 首次异常时间（各集群各自计时）
	calculatedAt map[string]int64                        // clusterID -> 最近一次 Calculate 用的时刻（FreshFinalRisks 沿用它）
	now          func() time.Time                        // 时序权重用的时钟；测试可换
}

// NewScorer 创建风险评分引擎
func NewScorer(config *RiskConfig) *Scorer {
	if config == nil {
		config = DefaultRiskConfig()
	}
	return &Scorer{
		config:       config,
		results:      make(map[string]*aiops.ClusterRisk),
		entityMap:    make(map[string]map[string]*aiops.EntityRisk),
		propagations: make(map[string][]*aiops.PropagationPath),
		firstAnomaly: make(map[string]map[string]int64),
		calculatedAt: make(map[string]int64),
		now:          time.Now,
	}
}

// SetClock 换时序权重用的时钟（测试按快照的节奏走时间）
func (s *Scorer) SetClock(now func() time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.now = now
}

// Calculate 执行三阶段风险评分
func (s *Scorer) Calculate(
	clusterID string,
	graph *aiops.DependencyGraph,
	anomalies []*aiops.AnomalyResult,
	sloCtx *SLOContext,
) *aiops.ClusterRisk {
	s.mu.Lock()
	defer s.mu.Unlock()

	now := s.now().Unix()
	s.calculatedAt[clusterID] = now

	// 更新本集群的首次异常时间记录
	firstAnomaly := s.updateFirstAnomalyTimes(clusterID, anomalies, now)

	// Stage 1: 局部风险
	localRisks := ComputeLocalRisks(anomalies, s.config)

	// Stage 2: 时序权重
	weightedRisks := ApplyTemporalWeights(localRisks, firstAnomaly, now, s.config.TemporalTimeConstant)

	// Stage 3: 图传播
	finalRisks, paths := Propagate(graph, weightedRisks, s.config.SelfWeight)
	s.propagations[clusterID] = paths

	// 构建 EntityRisk 列表
	entityRisks := buildEntityRisks(graph, firstAnomaly, localRisks, weightedRisks, finalRisks)
	attachSignals(entityRisks, anomalies)
	s.entityMap[clusterID] = entityRisks

	// 聚合 ClusterRisk
	clusterRisk := Aggregate(clusterID, entityRisks, finalRisks, sloCtx, s.config, now)
	s.results[clusterID] = clusterRisk

	return clusterRisk
}

// FreshFinalRisks 只用 keep 留下的异常重算一遍各实体传播后的风险（与最近一次 Calculate 同一份配置、同一份首次异常时刻、同一个时刻），
// 不改评分器里的任何记录。用来算「只按这一轮新证据」的风险：没有新证据的那几项拿掉后，传给依赖方的那一份也随之拿掉
func (s *Scorer) FreshFinalRisks(
	clusterID string,
	graph *aiops.DependencyGraph,
	anomalies []*aiops.AnomalyResult,
	keep func(*aiops.AnomalyResult) bool,
) map[string]float64 {
	s.mu.RLock()
	defer s.mu.RUnlock()
	kept := make([]*aiops.AnomalyResult, 0, len(anomalies))
	for _, a := range anomalies {
		if keep(a) {
			kept = append(kept, a)
		}
	}
	localRisks := ComputeLocalRisks(kept, s.config)
	weightedRisks := ApplyTemporalWeights(localRisks, s.firstAnomaly[clusterID], s.calculatedAt[clusterID], s.config.TemporalTimeConstant)
	finalRisks, _ := Propagate(graph, weightedRisks, s.config.SelfWeight)
	return finalRisks
}

// GetClusterRisk 获取集群风险
func (s *Scorer) GetClusterRisk(clusterID string) *aiops.ClusterRisk {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.results[clusterID]
}

// GetEntityRisks 获取实体风险列表
func (s *Scorer) GetEntityRisks(clusterID, sortBy string, limit int) []*aiops.EntityRisk {
	s.mu.RLock()
	defer s.mu.RUnlock()

	entityMap := s.entityMap[clusterID]
	if entityMap == nil {
		return nil
	}

	risks := make([]*aiops.EntityRisk, 0, len(entityMap))
	for _, r := range entityMap {
		risks = append(risks, r)
	}

	switch sortBy {
	case "r_local":
		sort.Slice(risks, func(i, j int) bool { return higherRisk(risks[i], risks[j], risks[i].RLocal, risks[j].RLocal) })
	default: // r_final
		sort.Slice(risks, func(i, j int) bool { return higherRisk(risks[i], risks[j], risks[i].RFinal, risks[j].RFinal) })
	}

	if limit > 0 && limit < len(risks) {
		risks = risks[:limit]
	}
	return risks
}

// GetEntityRisk 获取单个实体风险
func (s *Scorer) GetEntityRisk(clusterID, entityKey string) *aiops.EntityRisk {
	s.mu.RLock()
	defer s.mu.RUnlock()

	if m := s.entityMap[clusterID]; m != nil {
		return m[entityKey]
	}
	return nil
}

// GetPropagationPaths 获取指定实体的传播路径
func (s *Scorer) GetPropagationPaths(clusterID, entityKey string) []*aiops.PropagationPath {
	s.mu.RLock()
	defer s.mu.RUnlock()

	var result []*aiops.PropagationPath
	for _, p := range s.propagations[clusterID] {
		if p.To == entityKey || p.From == entityKey {
			result = append(result, p)
		}
	}
	return result
}

// GetEntityRiskMap 获取集群所有实体风险（供状态机评估）
func (s *Scorer) GetEntityRiskMap(clusterID string) map[string]*aiops.EntityRisk {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.entityMap[clusterID]
}

// updateFirstAnomalyTimes 记录本集群每个实体首次出现异常的时间，返回本集群的记录。
// 只增删本集群的记录：另一个集群的上报（哪怕有同名实体）不改本集群的计时
func (s *Scorer) updateFirstAnomalyTimes(clusterID string, anomalies []*aiops.AnomalyResult, now int64) map[string]int64 {
	times := s.firstAnomaly[clusterID]
	if times == nil {
		times = make(map[string]int64)
		s.firstAnomaly[clusterID] = times
	}
	currentAnomaly := map[string]bool{}
	for _, a := range anomalies {
		if a.IsAnomaly {
			currentAnomaly[a.EntityKey] = true
			if _, exists := times[a.EntityKey]; !exists {
				times[a.EntityKey] = now
			}
		}
	}
	// 清除本集群已恢复的实体
	for key := range times {
		if !currentAnomaly[key] {
			delete(times, key)
		}
	}
	return times
}

// higherRisk 分数高的在前；一样高的按实体键，每次读到的次序相同
func higherRisk(a, b *aiops.EntityRisk, scoreA, scoreB float64) bool {
	if scoreA != scoreB {
		return scoreA > scoreB
	}
	return a.EntityKey < b.EntityKey
}

// buildEntityRisks 构建 EntityRisk 映射；firstAnomalyTimes 是本集群的首次异常记录
func buildEntityRisks(
	graph *aiops.DependencyGraph,
	firstAnomalyTimes map[string]int64,
	localRisks, weightedRisks, finalRisks map[string]float64,
) map[string]*aiops.EntityRisk {
	entityRisks := make(map[string]*aiops.EntityRisk, len(graph.Nodes))

	for key, node := range graph.Nodes {
		rLocal := localRisks[key]
		rWeighted := weightedRisks[key]
		rFinal := finalRisks[key]

		wTime := 1.0
		if rLocal > 0 {
			wTime = rWeighted / rLocal
		}

		firstAnomaly := firstAnomalyTimes[key]

		entityRisks[key] = &aiops.EntityRisk{
			EntityKey:    key,
			EntityType:   node.Type,
			Namespace:    node.Namespace,
			Name:         node.Name,
			RLocal:       rLocal,
			WTime:        wTime,
			RWeighted:    rWeighted,
			RFinal:       rFinal,
			RiskLevel:    aiops.RiskLevel(rFinal),
			FirstAnomaly: firstAnomaly,
		}
	}

	return entityRisks
}

// maxSignalsPerEntity 每个实体最多挂几条触发信号
const maxSignalsPerEntity = 3

// attachSignals 把推高本地风险的异常挂到实体上（只取 IsAnomaly，按 Score 倒序，最多 3 条）
func attachSignals(entityRisks map[string]*aiops.EntityRisk, anomalies []*aiops.AnomalyResult) {
	byEntity := map[string][]*aiops.AnomalyResult{}
	for _, a := range anomalies {
		if a.IsAnomaly {
			byEntity[a.EntityKey] = append(byEntity[a.EntityKey], a)
		}
	}
	for key, list := range byEntity {
		er := entityRisks[key]
		if er == nil {
			continue
		}
		sort.SliceStable(list, func(i, j int) bool { return list[i].Score > list[j].Score })
		if len(list) > maxSignalsPerEntity {
			list = list[:maxSignalsPerEntity]
		}
		er.Signals = make([]aiops.RiskSignal, len(list))
		for i, a := range list {
			er.Signals[i] = riskSignalOf(a)
		}
	}
}

// riskSignalOf 一条异常 → 风险信号：给人的原文与给模型的原文各按各的写法渲染（没有单独的给模型原文时留空）
func riskSignalOf(a *aiops.AnomalyResult) aiops.RiskSignal {
	signal := aiops.RiskSignal{Metric: a.MetricName, Score: a.Score, Detail: aiops.DescribeAnomaly(a), Reason: a.Reason, Level: aiops.LevelOf(a), Value: a.CurrentValue, Normal: a.Baseline}
	if a.ModelDetail != "" {
		signal.ModelDetail = aiops.DescribeAnomalyForModel(a)
	}
	return signal
}
