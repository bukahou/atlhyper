// snapshot_wiring.go 装配主控：收下一份快照之后做的事。

package atlhyper_master

import (
	"context"
	"time"

	"go.opentelemetry.io/otel"

	"AtlHyper/atlhyper_master/code/codelocate"
	"AtlHyper/atlhyper_master/code/codelocate/imagemeta"
	"AtlHyper/atlhyper_master/code/codelocate/live"
	"AtlHyper/atlhyper_master/detect/datagap/loggap"
	"AtlHyper/atlhyper_master/intake/persist"
	"AtlHyper/atlhyper_master/intake/processor"
	"AtlHyper/atlhyper_master/machines"
	"AtlHyper/atlhyper_master/onboard/conformance"
	"AtlHyper/atlhyper_master/self/config"
	"AtlHyper/atlhyper_master/services/servicememory"
	"AtlHyper/atlhyper_master/services/servicenaming"
	"AtlHyper/atlhyper_master/wiring"
)

// newDetection 每收一份快照要推进一遍的那几样
func newDetection(cfg *config.AppConfig, data storageParts) (*wiring.Detection, error) {
	return wiring.NewDetection(wiring.DetectionConfig{
		DB: data.db, DBPath: data.dbPath, Store: data.store, HeartbeatExpire: cfg.DataHub.HeartbeatExpire,
		Events: persist.EventPersistConfig{
			RetentionDays:   cfg.Event.RetentionDays,
			MaxCount:        cfg.Event.MaxCount,
			CleanupInterval: cfg.Event.CleanupInterval,
			TestTools:       cfg.TestTools.List(),
		},
	})
}

// imageMetaRequestTimeout 读镜像仓库时每个 HTTP 请求的超时（含取匿名令牌）
const imageMetaRequestTimeout = 10 * time.Second

// intakeParts 收下快照的处理器，与写进 DataHub 之前给快照补上去的几样
type intakeParts struct {
	serviceWorkloads servicememory.Memory
	conformance      *conformance.Memory
	serviceColors    *servicenaming.Colors
	logGaps          *loggap.Memory
	imageMeta        *imagemeta.Cache
	codeRefresher    *codelocate.Refresher
	processor        processor.SnapshotProcessor
}

// newIntake 处理器最后造：它存下快照之后推进 detection
func newIntake(data storageParts, outside *machines.Service, detection *wiring.Detection) intakeParts {
	// 链路服务名与 Deployment 的对应：Deployment 还在就一直记着（Agent 只带最近 7 天的），快照写入之前补进去
	serviceWorkloads := servicememory.NewServiceWorkloadMemory(data.db.TracedServiceWorkloads)
	conformanceMemory := conformance.NewReportMemory().WithStore(data.db.ConformanceReport)
	if err := conformanceMemory.Restore(context.Background()); err != nil {
		log.Warn("接入体检的上一次结果没读回来，等 Station 下一次带", "err", err)
	}
	// 每个服务在页面上是第几种颜色：第一次见到时分好、记进库，要排在补上「见过的服务」之后
	serviceColors := servicenaming.NewColors(data.db.ServiceColors)
	if err := serviceColors.Load(context.Background()); err != nil {
		log.Warn("服务的颜色没读回来，收到快照时再读", "err", err)
	}
	logGaps := loggap.NewGapMemory() // 日志平时最长的空档（日志新鲜度判断流用），只在内存里

	// 代码来源：按镜像摘要读 OCI 标注（公开镜像匿名读，结果按摘要存库）、每个工作负载跑过哪些摘要；后台每分钟一轮，只读快照
	imageMeta := imagemeta.NewImageMetaCache(imagemeta.NewOCIReader(imageMetaRequestTimeout), data.db.CodeLocate, imagemeta.DefaultLimits)
	codeHistory := live.NewWorkloadHistory(data.db.CodeLocate)
	codeRefresher := codelocate.NewCodeSourceRefresher(data.store, data.store, imageMeta, codeHistory)

	// 初始化 Processor（写入路径）：收下快照就回 Agent，下面几步在后台按集群一份一份做
	proc := processor.NewProcessor(processor.Config{
		Store: data.store,
		// 链路服务名对应、接入体检的完整结果（只带摘要的那几份补成记下的）
		Enricher:           processor.ChainEnrichers(serviceWorkloads, serviceColors, conformanceMemory, logGaps, detection.Clocks, detection.NodeAgents, outside),
		OnSnapshotReceived: detection.OnSnapshot,
		Meter:              otel.Meter(processor.MeterName),
	})
	log.Info("数据处理器初始化完成")

	return intakeParts{
		serviceWorkloads: serviceWorkloads, conformance: conformanceMemory, serviceColors: serviceColors, logGaps: logGaps,
		imageMeta: imageMeta, codeRefresher: codeRefresher, processor: proc,
	}
}
