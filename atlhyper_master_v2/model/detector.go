package model

// DetectorKey 能关的系统自带检测（与规格的 DetectorKey 枚举一致，测试核对）
type DetectorKey string

const (
	// DetectorBaseline 和平时比：每项指标与它自己的指数平均比，偏离超过几倍标准差算异常
	DetectorBaseline DetectorKey = "baseline"
	// DetectorContainer 容器出问题：反复崩溃、内存超限被杀、拉不到镜像、配置错误、刚崩溃过、就绪检查没过
	DetectorContainer DetectorKey = "container"
	// DetectorAgentOffline Agent 失联：心跳超过一段时间没更新（通知模块的心跳告警）
	DetectorAgentOffline DetectorKey = "agent_offline"
)

// DetectorKeys 页面上的顺序
var DetectorKeys = []DetectorKey{DetectorBaseline, DetectorContainer, DetectorAgentOffline}

// Detector 一项自带检测：开没开、怎么判（参数只读）
type Detector struct {
	Key     DetectorKey    `json:"key"`
	Enabled bool           `json:"enabled"`
	Params  DetectorParams `json:"params"`
}

// DetectorParams 判断用的参数，每项只填自己用到的
type DetectorParams struct {
	// 和平时比
	Sigma         float64 `json:"sigma,omitempty"`         // 偏离超过几倍标准差
	WindowSamples int     `json:"windowSamples,omitempty"` // 指数平均大约看最近多少次采样
	WarmupSamples int     `json:"warmupSamples,omitempty"` // 新对象先学多少次采样才判
	// 容器出问题
	Reasons            []string `json:"reasons,omitempty"`            // 算作出问题的容器状态代码
	RecentCrashSeconds int      `json:"recentCrashSeconds,omitempty"` // 运行中但这么久内崩溃过也算
	// Agent 失联
	OfflineSeconds int `json:"offlineSeconds,omitempty"` // 心跳超过这么久没更新算失联
}

// DetectorList 自带检测的列表
type DetectorList struct {
	Detectors []Detector `json:"detectors"`
}

// DetectorUpdate PUT 的请求体；enabled 必填（缺了不当成关）
type DetectorUpdate struct {
	Enabled *bool `json:"enabled"`
}
