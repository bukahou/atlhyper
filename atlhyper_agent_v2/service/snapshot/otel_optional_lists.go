// otel_optional_lists.go 概览列表里可选的几路：接上了哪个才查哪个。

package snapshot

import (
	"context"
	"sync"

	"AtlHyper/model_v3/cluster"
)

// queryOptionalLists 与必有的几路一起并行查（wg 由调用方等），结果写进 snapshot（经 mu）
func (s *snapshotService) queryOptionalLists(ctx context.Context, snapshot *cluster.OTelSnapshot, wg *sync.WaitGroup, mu *sync.Mutex, markFailed func(signal string)) {
	// 各服务运行时最新值（基线判运行时异常）
	if s.runtimeNow != nil {
		wg.Add(1)
		go func() {
			defer wg.Done()
			result, err := s.runtimeNow.LatestRuntimeByService(ctx)
			if err != nil {
				log.Warn("Dashboard RuntimeNow 查询失败", "err", err)
				markFailed(cluster.OTelSignalRuntime)
				return
			}
			mu.Lock()
			snapshot.RuntimeNow = result
			mu.Unlock()
		}()
	}

	// 各 PVC 现在的用量（告警条件判存储卷用量）
	if s.volumesNow != nil {
		wg.Add(1)
		go func() {
			defer wg.Done()
			result, err := s.volumesNow.LatestVolumeUsage(ctx)
			if err != nil {
				log.Warn("Dashboard VolumesNow 查询失败", "err", err)
				return
			}
			mu.Lock()
			snapshot.VolumesNow = result
			mu.Unlock()
		}()
	}

	// 不在 K8s 里的机器
	if s.machines != nil {
		wg.Add(1)
		go func() {
			defer wg.Done()
			result, err := s.machines.ListMachineMetrics(ctx)
			if err != nil {
				log.Warn("Dashboard Machines 查询失败", "err", err)
				return
			}
			mu.Lock()
			snapshot.Machines = result
			mu.Unlock()
		}()
	}

	if s.scripts != nil {
		wg.Add(1)
		go func() {
			defer wg.Done()
			result, err := s.scripts.ListMachineScripts(ctx)
			if err != nil {
				log.Warn("Dashboard MachineScripts 查询失败", "err", err)
				return
			}
			mu.Lock()
			snapshot.MachineScripts = result
			mu.Unlock()
		}()
	}

	// 采集器收与写的情况
	if s.intake != nil {
		wg.Add(1)
		go func() {
			defer wg.Done()
			result, err := s.intake.RecentTelemetryIntake(ctx)
			if err != nil {
				log.Warn("Dashboard Intake 查询失败", "err", err)
				return
			}
			mu.Lock()
			snapshot.Intake = result
			mu.Unlock()
		}()
	}

	// 各节点的丢包
	if s.packetDrops != nil {
		wg.Add(1)
		go func() {
			defer wg.Done()
			result, err := s.packetDrops.RecentPacketDrops(ctx)
			if err != nil {
				log.Warn("Dashboard PacketDrops 查询失败", "err", err)
				return
			}
			mu.Lock()
			snapshot.PacketDrops = result
			mu.Unlock()
		}()
	}
}
