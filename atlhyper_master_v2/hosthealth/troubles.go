package hosthealth

import (
	"cmp"
	"slices"
	"time"

	"AtlHyper/atlhyper_master_v2/aiops"
	"AtlHyper/atlhyper_master_v2/aiops/severity"
	"AtlHyper/atlhyper_master_v2/alertcond"
	"AtlHyper/atlhyper_master_v2/model"
)

const (
	// goneAfter 一样东西不见了满这么久才算不在了：送来的一批可能分两次进库
	goneAfter = 30 * time.Minute
	// unreadAfter 读盘的没有了、节点不在集群里了满这么久，之前说的那件事不再接着说
	unreadAfter = 24 * time.Hour
)

// Registered 外面的机器还在不在登记的里面（machines.Service 满足）
type Registered interface {
	IsRegistered(clusterID, machine string) bool
}

// SetMachines 接上外面的机器：吊销了的不再说
func (b *Book) SetMachines(m Registered) { b.machines = m }

type hostKey struct{ clusterID, host string }

// hostSeen 上一次看见一台机器是什么时候
type hostSeen struct {
	at      time.Time
	outside bool
}

// round 一轮里看到的（alertcond.MachineTroubles）
type round struct {
	all  []aiops.MachineTrouble
	seen map[string]bool // 看过至少一遍的集群
	over map[hostKey]string
	// unknown 有在说的，可是说不出现在怎样
	unknown map[hostKey]bool
}

// HardwareTroubles 见 alertcond.HardwareSource。说不说只看 record.Told：第一次看见就这样的不在里面
func (b *Book) HardwareTroubles() alertcond.MachineTroubles {
	b.mu.Lock()
	defer b.mu.Unlock()
	r := &round{seen: map[string]bool{}, over: map[hostKey]string{}, unknown: map[hostKey]bool{}}
	for clusterID := range b.looked {
		r.seen[clusterID] = true
	}
	hosts := map[hostKey]map[string]*record{}
	for key, rec := range b.records {
		if r.seen[key.clusterID] && len(rec.Told) > 0 {
			host := hostKey{key.clusterID, key.host}
			if hosts[host] == nil {
				hosts[host] = map[string]*record{}
			}
			hosts[host][key.name] = rec
		}
	}
	for host, records := range hosts {
		b.judgeHost(r, host, records)
	}
	slices.SortFunc(r.all, func(a, b aiops.MachineTrouble) int {
		return cmp.Or(cmp.Compare(a.ClusterID, b.ClusterID), cmp.Compare(a.Target, b.Target))
	})
	return r
}

func (b *Book) judgeHost(r *round, host hostKey, records map[string]*record) {
	seen, reports := b.hosts[host]
	registered := b.machines != nil && b.machines.IsRegistered(host.clusterID, host.host)
	switch {
	case reports && seen.outside && b.machines != nil && !registered,
		!registered && b.now().Sub(cmp.Or(seen.at, b.looked[host.clusterID])) >= unreadAfter: // 外面的机器关几天不算没有了
		r.over[host] = aiops.ItemOverGone
		return
	}
	t := aiops.MachineTrouble{Detector: aiops.DetectorHardwareFailing, ClusterID: host.clusterID, Target: host.host, Kind: aiops.EntityNodeHardware, Severity: severity.Medium,
		Hardware: &aiops.HardwareTrouble{Host: host.host, Outside: seen.outside, Findings: []aiops.HardwareFact{}}}
	if seen.outside {
		t.Kind = aiops.EntityMachineHardware
	}
	for name, rec := range records {
		switch {
		case !rec.missing.IsZero() && b.now().Sub(rec.missing) >= goneAfter:
			r.over[host] = cmp.Or(r.over[host], aiops.ItemOverGone)
			continue
		case !rec.unread.IsZero() && b.now().Sub(rec.unread) >= unreadAfter:
			r.over[host] = aiops.ItemOverQuiet
			continue
		case rec.now == nil: // 主控刚起来，这一样还没有送来过
			r.unknown[host] = true
			continue
		}
		if rec.Part == model.HealthPartDisk {
			name = rec.Device
		}
		for _, f := range rec.now {
			since := rec.Told[f.Code]
			if since.IsZero() || f.Code == model.HealthSectorsBad {
				continue
			}
			if f.Tone == model.ToneCrit {
				t.Severity = severity.High
			}
			if t.Since.IsZero() || since.Before(t.Since) {
				t.Since = since
			}
			t.Hardware.Findings = append(t.Hardware.Findings, factOf(rec, name, f))
		}
	}
	if t.Value = len(t.Hardware.Findings); t.Value == 0 {
		return
	}
	order := model.HealthCodes()
	slices.SortFunc(t.Hardware.Findings, func(a, b aiops.HardwareFact) int {
		return cmp.Or(cmp.Compare(toneRank(model.Tone(a.Tone)), toneRank(model.Tone(b.Tone))),
			cmp.Compare(slices.Index(order, model.HealthCode(a.Code)), slices.Index(order, model.HealthCode(b.Code))), cmp.Compare(a.Name, b.Name))
	})
	r.all = append(r.all, t)
}

func factOf(rec *record, name string, f fact) aiops.HardwareFact {
	out := aiops.HardwareFact{Part: string(rec.Part), Name: name, Model: rec.Model, Code: string(f.Code), Tone: string(f.Tone), Value: f.Value, From: f.From}
	switch rec.Part {
	case model.HealthPartPool:
		out.Name = name[len(poolPrefix):]
	case model.HealthPartMemory:
		out.Name = ""
	}
	return out
}

func (r *round) All() []aiops.MachineTrouble { return r.all }

// Over 见 alertcond.MachineTroubles
func (r *round) Over(_, clusterID, target string) (over string, known bool) {
	host := hostKey{clusterID, target}
	if !r.seen[clusterID] || r.unknown[host] {
		return "", false
	}
	return r.over[host], true
}

var _ alertcond.HardwareSource = (*Book)(nil)
