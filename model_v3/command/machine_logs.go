// machine_logs.go query_machine_logs 的参数与结果：外面的机器的日志。与集群里应用的日志分开两张表、两个指令。

package command

import (
	"errors"
	"fmt"

	logmodel "AtlHyper/model_v3/log"
	"AtlHyper/model_v3/machine"
)

// QueryMachineLogsParams 一台机器的日志
type QueryMachineLogsParams struct {
	Machine string `json:"machine"` // 登记的名字
	TimeWindow
	// Source 与 Origin 只要这个来源的：machine.LogSource*，与具体哪一个（LogEntry.Origin 的写法）
	Source string `json:"source,omitempty"`
	Origin string `json:"origin,omitempty"`
	Level  string `json:"level,omitempty"` // error / warn / info / other
	Query  string `json:"query,omitempty"`
	Limit  int    `json:"limit,omitempty"`
	Offset int    `json:"offset,omitempty"`
	// Overview 另给柱图、各级别与各来源的条数：第一页才要
	Overview bool `json:"overview,omitempty"`
}

// ToParams 转成 Command.Params
func (p QueryMachineLogsParams) ToParams() map[string]any { return toParams(p) }

// maxLogOrigin 哪一个来源最长多少（文件的路径）
const maxLogOrigin = 256

// Validate 取值范围
func (p QueryMachineLogsParams) Validate() error {
	if err := machine.ValidateName(p.Machine); err != nil {
		return err
	}
	switch p.Source {
	case "", machine.LogSourceJournal, machine.LogSourceContainer, machine.LogSourceFile:
	default:
		return errors.New("source 只能是 journal、container、file")
	}
	switch p.Level {
	case "", logmodel.LevelError, logmodel.LevelWarn, logmodel.LevelInfo, logmodel.LevelOther:
	default:
		return errors.New("level 只能是 error、warn、info、other")
	}
	if p.Origin != "" && p.Source == "" {
		return errors.New("origin 要与 source 一起给")
	}
	if len(p.Origin) > maxLogOrigin {
		return fmt.Errorf("origin 不超过 %d 个字符", maxLogOrigin)
	}
	if p.Limit < 0 || p.Limit > MaxLogLimit {
		return fmt.Errorf("limit 须在 0–%d 之间，收到 %d", MaxLogLimit, p.Limit)
	}
	if p.Offset < 0 || p.Offset+p.Limit > MaxLogRows {
		return fmt.Errorf("最多往前翻到第 %d 条（offset + limit），收到 %d + %d", MaxLogRows, p.Offset, p.Limit)
	}
	return p.TimeWindow.Validate()
}

// MachineLogs query_machine_logs 的结果
type MachineLogs struct {
	Logs  []machine.LogEntry `json:"logs"` // 新的在前
	Total int64              `json:"total"`
	// 以下只有要了 Overview 才有
	IntervalMs int64                     `json:"intervalMs"`
	Points     []logmodel.HistogramPoint `json:"points"`
	Levels     logmodel.LevelCounts      `json:"levels"`
	// Origins 不按来源筛的条数，多的在前
	Origins []machine.LogOrigin `json:"origins"`
}
