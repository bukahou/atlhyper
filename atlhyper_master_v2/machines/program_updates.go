package machines

import (
	"context"
	"errors"
	"slices"
	"time"

	"AtlHyper/atlhyper_master_v2/machines/updates"
	"AtlHyper/model_v3/machine"
)

// 从网页更新机器上的程序：上面的与主控带着的谁新谁旧、能不能从网页换。先后与进度在 updates 包里

// onlineWithin 这么久之内收到过它的数据才叫它换：平时 15 秒一批。没有在送的换上了也证明不了自己
const onlineWithin = 2 * time.Minute

// ProgramState 一台机器上的程序与主控带着的比
type ProgramState string

const (
	ProgramCurrent   ProgramState = "current"    // 就是主控带着的那一版
	ProgramWeb       ProgramState = "web"        // 旧了，能从网页更新
	ProgramByCommand ProgramState = "by_command" // 旧了，要到那台机器上跑命令，见 ProgramWhy
	ProgramNewer     ProgramState = "newer"      // 比主控带着的还新：主控退回过旧的一版
	ProgramUnknown   ProgramState = "unknown"    // 说不出：还没有说过装的是哪一版，或有一边是本地构建的
)

// ProgramWhy 旧了，为什么不能从网页更新
type ProgramWhy string

const (
	WhyUnsigned  ProgramWhy = "unsigned"   // 主控带着的这一版没有签名
	WhyNoUpdater ProgramWhy = "no_updater" // 装的时候还没有负责换程序的那个服务：再跑一次命令就有了
	WhyTurnedOff ProgramWhy = "turned_off" // 安装时关掉了
)

// CompareProgram 一台机器上的程序与主控带着的比
func (s *Service) CompareProgram(m Machine) (ProgramState, ProgramWhy) {
	in := m.Installed
	switch {
	case in == nil && !m.InstalledByOlder():
		return ProgramUnknown, ""
	case in == nil, in.Program == "": // 早先的装法
		if _, ok := s.programs.Any(); !ok {
			return ProgramUnknown, ""
		}
		return ProgramByCommand, WhyNoUpdater
	}
	carried, ok := s.programs.Carried(in.platform())
	switch built := carried.Built.Unix(); {
	case !ok:
		return ProgramUnknown, ""
	case in.Program == carried.Version:
		return ProgramCurrent, ""
	case carried.Built.IsZero(), in.Built == 0:
		return ProgramUnknown, ""
	case in.Built > built:
		return ProgramNewer, ""
	case in.Built == built: // 同一个提交
		return ProgramCurrent, ""
	case in.Updater == machine.UpdaterOff:
		return ProgramByCommand, WhyTurnedOff
	case in.Updater != machine.UpdaterReady:
		return ProgramByCommand, WhyNoUpdater
	case !carried.Signed:
		return ProgramByCommand, WhyUnsigned
	}
	return ProgramWeb, ""
}

// CanUpdate 现在能不能叫它换：能从网页更新，并且在送数据
func (s *Service) CanUpdate(m Machine) bool {
	state, _ := s.CompareProgram(m)
	return state == ProgramWeb && m.SilentSince.IsZero() && s.now().Sub(m.LastSeenAt) <= onlineWithin
}

// RerunCommand 要在那台机器上再跑一次安装脚本时的那条短命令：由装着的程序核对过再跑。
// 程序没有这个本事、不认得签脚本的那把钥匙（换过了）、主控的脚本没有签名、或主控退回过旧的一版（它不跑比自己旧的）时为空，用下载脚本的那条
func (s *Service) RerunCommand(m Machine) string {
	script, in := s.programs.script(), m.Installed
	if script.release == nil || in == nil || !slices.Contains(in.ScriptKeys, script.signer) || in.Built == 0 || in.Built > script.built.Unix() {
		return ""
	}
	return machine.RerunCommand
}

// CarriedProgram 主控带着的程序，几种都带着时说的是 Linux 的那一份；没有带时 ok 为假
func (s *Service) CarriedProgram() (Carried, bool) { return s.programs.Any() }

// versionFor 主控带着的、给这台机器用的是哪一版；还不知道它是什么机器时说 Linux 的
func (s *Service) versionFor(m Machine) string {
	if m.Installed != nil {
		if carried, ok := s.programs.Carried(m.Installed.platform()); ok {
			return carried.Version
		}
	}
	return s.programs.Version()
}

// LatestUpdate 一台最近的一次更新；从来没有过时 ok 为假
func (s *Service) LatestUpdate(m Machine) (updates.Update, bool) { return s.updates.Latest(m.ID) }

// AutoUpdate 这个集群开没开自动更新
func (s *Service) AutoUpdate(clusterID string) bool { return s.updates.Auto(clusterID) }

// UpdatesStoppedAt 这个集群里没有换成主控带着的这一版的几台：开着自动更新的，停在这一版
func (s *Service) UpdatesStoppedAt(clusterID string) []string {
	var versions []string
	for _, carried := range s.programs.releases() {
		versions = append(versions, carried.Version)
	}
	return s.updates.StoppedAt(clusterID, versions...)
}

var (
	// ErrCannotUpdate 现在不能从网页更新
	ErrCannotUpdate = errors.New("这台机器现在不能从网页更新")
	// ErrNothingToUpdate 这个集群里没有能换的
	ErrNothingToUpdate = errors.New("没有能从网页更新的机器")
)

// UpdateProgram 叫一台换成主控带着的那一版；已经在排、在换的，或现在不能换的返回 ErrCannotUpdate
func (s *Service) UpdateProgram(ctx context.Context, id, by string) (Machine, error) {
	m, err := s.registry.change(id, func(*Machine) {})
	if err != nil {
		return Machine{}, err
	}
	n, err := s.updates.Request(ctx, m.ClusterID, []string{id}, by)
	if err == nil && n == 0 {
		err = ErrCannotUpdate
	}
	return m, err
}

// UpdateAllPrograms 一个集群下面能换的全部，一台一台来；返回排上了几台
func (s *Service) UpdateAllPrograms(ctx context.Context, clusterID, by string) (int, error) {
	n, err := s.updates.Request(ctx, clusterID, nil, by)
	if err == nil && n == 0 {
		err = ErrNothingToUpdate
	}
	return n, err
}

// SetAutoUpdate 开、关一个集群的自动更新。没有这个集群时返回 ErrNoCluster
func (s *Service) SetAutoUpdate(ctx context.Context, clusterID string, on bool) error {
	if _, known, err := s.registry.clusters.NodeNames(ctx, clusterID); err != nil {
		return err
	} else if !known {
		return ErrNoCluster
	}
	return s.updates.SetAuto(ctx, clusterID, on)
}

// fleet 给 updates 看的各台机器
type fleet struct{ s *Service }

func (f fleet) Clusters() []string {
	var out []string
	for _, m := range f.s.List("") {
		if !slices.Contains(out, m.ClusterID) {
			out = append(out, m.ClusterID)
		}
	}
	return out
}

func (f fleet) Updatable(clusterID string) []updates.Target {
	var out []updates.Target
	for _, m := range f.s.List(clusterID) {
		if f.s.CanUpdate(m) {
			carried, _ := f.s.programs.Carried(m.Installed.platform())
			out = append(out, updates.Target{MachineID: m.ID, Name: m.Name, Version: carried.Version, From: m.Installed.Program})
		}
	}
	return out
}

func (f fleet) ClusterOf(id string) (string, bool) {
	m, ok := f.s.Get(id)
	return m.ClusterID, ok
}
