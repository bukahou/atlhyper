package investigation

import (
	"context"
	"fmt"
	"time"

	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/model/probe"
)

// ProbeTargetReader 一个域名打开哪个地址、怎样算没打开（probes.Service 满足）
type ProbeTargetReader interface {
	ProbeCriteria(ctx context.Context, clusterID, host string) (model.ProbeCriteria, error)
}

// SetProbeTargets 接上探测配置：自带检测开的事件，调查与复盘的上下文写出检测目标的路径、期望与门槛
func (e *Enricher) SetProbeTargets(r ProbeTargetReader) { e.probeTargets = r }

// detectorTargetView 开立事件的自带检测：哪一项、检测目标（域名）与这个域名生效的探测配置
type detectorTargetView struct {
	key    model.DetectorKey
	host   string
	target *model.ProbeCriteria // 读不到或没接上探测配置时为 nil
}

// readDetectorTarget 不是自带检测开的事件为 nil；读探测配置失败只记日志（上下文写「这一次没读到」）
func (e *Enricher) readDetectorTarget(ctx context.Context, inc *database.AIOpsIncident) *detectorTargetView {
	if inc.Source != database.IncidentSourceDetector || inc.DetectorTarget == "" {
		return nil
	}
	v := &detectorTargetView{key: model.DetectorKey(inc.DetectorKey), host: inc.DetectorTarget}
	if v.key != model.DetectorProbeUnreachable || e.probeTargets == nil {
		return v
	}
	t, err := e.probeTargets.ProbeCriteria(ctx, inc.ClusterID, inc.DetectorTarget)
	if err != nil {
		log.Warn("读检测目标的探测配置失败，上下文写没读到", "incident", inc.ID, "host", inc.DetectorTarget, "err", err)
		return v
	}
	v.target = &t
	return v
}

// describeDetectorTarget 上下文里「开立这起事件的自带检测」一节：口径取各检测自己的常量（与设置页「怎么判断」同一份）。
// ⛔ 不写工具名（这一节也进后台摘要，后台没有工具）
func describeDetectorTarget(v *detectorTargetView, subject string) string {
	if v == nil {
		return ""
	}
	head := fmt.Sprintf("这起事件由自带检测「%s」开立", model.DetectorLabel(string(v.key)))
	var text string
	switch v.key {
	case model.DetectorProbeUnreachable:
		recovery := "之后 " + secondsText(model.ProbeRecoverSeconds) + " 里每一次都打得开才算恢复，中间失败一次重新计时（时好时坏时事件一直进行中）。"
		if t := v.target; t != nil {
			text = fmt.Sprintf("%s，检测目标是对外域名 %s：每 %d 秒从集群外面访问一次（路径 %s），回 %s 算打得开，%s"+
				"判定口径：连续 %d 次没打开算打不开（开事件或复发）；%s",
				head, v.host, t.IntervalSeconds, t.Path, expectText(t.Expect), clientErrorText(t.ClientErrorUnverified), t.FailAfter, recovery)
		} else {
			text = fmt.Sprintf("%s，检测目标是对外域名 %s；它的探测配置（路径、期望、间隔、连续失败几次）这一次没读到（不是没有）。"+
				"判定口径：连续失败够门槛算打不开（开事件或复发）；%s", head, v.host, recovery)
		}
	case model.DetectorCertExpiring:
		text = fmt.Sprintf("%s，检测目标是对外域名 %s 的 TLS 证书（从集群外面探测时取到的）。"+
			"判定口径：剩余不到 %d 天、且最近 %d 天里到期时间没有往后推（没有续期迹象）算快到期。",
			head, v.host, model.ProbeCertWarnDays, model.ProbeCertRenewLookbackDays)
	case model.DetectorMachineSilent:
		return fmt.Sprintf("%s：不在这个集群里的机器 %s（或与它同时停下来的几台）没有数据送来了。它不是 K8s 的节点，上面没有 Pod。"+
			"可能是关机、断网，或它上面的监控程序停了，从这里分不出来；看得到的只有它停下来之前的指标。", head, v.host)
	case model.DetectorScriptFailed, model.DetectorScriptLate:
		machine, script := aiops.SplitMachineItem(v.host)
		text = fmt.Sprintf("%s：说的是机器 %s 上的脚本 %s。那台机器不在这个集群里，不是 K8s 的节点，上面没有 Pod。", head, machine, script)
		if v.key == model.DetectorScriptFailed {
			return text + "判定口径：最近跑完的那一次失败了（systemd 说服务失败，或退出码不是 0）；再跑成功一次就算恢复。"
		}
		return text + "判定口径：平时多久跑一次是从最近几次推出来的，过了该跑的时刻、再等平时间隔的一半（最少 10 分钟、最多 6 小时）还没有跑。"
	case model.DetectorDiskFilling:
		host, mount := aiops.SplitDiskTarget(v.host)
		return fmt.Sprintf("%s：说的是 %s 上挂在 %s 的那块盘（同一个分区挂在几处的只算一块）。它可以是集群的节点，也可以是不在集群里的机器。"+
			"判定口径：数据盘照现在的速度 %d 天内会满、或只剩不到 %g%% 算要注意，%d 天内、不到 %g%% 算要紧；外面的机器的系统盘用到 %g%%。"+
			"用了多少、照现在的速度哪天满，用节点（query_nodes）、机器（query_machines）与容量（query_capacity）的工具查；盘里是什么文件从这里看不到。",
			head, host, mount, model.DataDiskWarnDays, model.DataDiskWarnLeftPct, model.DataDiskCritDays, model.DataDiskCritLeftPct, model.ResourceCritPct)
	case model.DetectorHardwareFailing:
		return fmt.Sprintf("%s：说的是 %s 这台机器自己的盘、软 RAID、ZFS 的池、内存。它可以是集群的节点，也可以是不在集群里的机器。"+
			"判定口径：盘自己说要坏了、已经只能读、读不出的扇区在变多、软 RAID 或 ZFS 的池少了盘、内存有纠不回来的错算要紧；"+
			"寿命用掉 %d%%、照这样 %d 天内到头、备用块低过盘自己的线、内存一天纠了 %d 次以上算要注意。第一次看见时就这样的不提醒。"+
			"现在每块盘怎样，用节点（query_nodes）、机器（query_machines）的工具查；盘每小时读一次，睡着的机械盘不叫醒。",
			head, v.host, model.HealthWearWarnPct, model.HealthWearOutDays, model.HealthMemoryPerDay)
	case model.DetectorMiddlewareTrouble:
		return fmt.Sprintf("%s：说的是集群里的一套数据库或缓存 %s（编号 %s）。判定口径：不会淘汰的内存、连接用到上限的 %g%%（%g%% 算要紧）、拒绝过连接、从的断了或落后很多、"+
			"原来连得上的连不上了、TiDB 的存储节点不在或空间低、少副本、淘汰得比平时多很多，连着 %s才算；都没有了满 %s算恢复。头一次看见时就这样的不提醒。"+
			"它现在怎样、各实例的数、谁在用，用中间件的工具（query_middleware）查。",
			head, aiops.NewMiddlewareTrouble(v.host).Label, v.host, model.MiddlewareFullWarnPct, model.MiddlewareFullCritPct,
			secondsText(int(model.MiddlewareTellAfter.Seconds())), secondsText(int(model.MiddlewareBackAfter.Seconds())))
	case model.DetectorContainerStopped:
		machine, container := aiops.SplitMachineItem(v.host)
		return fmt.Sprintf("%s：说的是机器 %s 上的 Docker 容器 %s。那台机器不在这个集群里，它不是 K8s 的 Pod。"+
			"判定口径：平时一直开着的，停下来 5 分钟没有起来、也没有删掉；是自己退出的还是有人停的，从这里分不出来。", head, machine, container)
	default:
		return fmt.Sprintf("%s，检测目标是 %s。", head, v.host)
	}
	if subject != "" && subject != v.host {
		text += fmt.Sprintf("\n事件主体 %s 是这个域名背后的入口（按背后的服务命名，不是域名）；从外面的探测结果与入口的请求数据都按域名 %s 查。", subject, v.host)
	}
	return text
}

// clientErrorText 期望之外的回应怎么算
func clientErrorText(unverified bool) string {
	if unverified {
		return "5xx 与没收到回应算没打开；4xx 不算没打开，也不说明它正常 —— 没人给这个域名填过检查地址，默认打开的首页也从来没打开成功过，" +
			"接口类服务的首页多半本来就回 404。"
	}
	return "其余状态码与没收到回应都算没打开。"
}

// expectText 期望写成话
func expectText(expect string) string {
	if expect == probe.Expect2xx3xx {
		return "2xx 或 3xx"
	}
	return "2xx"
}

// secondsText 秒数写成「N 分钟」或「N 秒」
func secondsText(seconds int) string {
	d := time.Duration(seconds) * time.Second
	if d >= time.Minute && d%time.Minute == 0 {
		return fmt.Sprintf("%d 分钟", int(d.Minutes()))
	}
	return fmt.Sprintf("%d 秒", seconds)
}
