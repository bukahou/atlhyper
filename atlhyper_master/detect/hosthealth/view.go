package hosthealth

import (
	"cmp"
	"slices"
	"strings"
	"time"

	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model_v3/metrics"
)

// View 一台机器的，给页面照着画；outside 是不在 K8s 里的机器。b 为 nil 时没有以前的可比
func (b *Book) View(clusterID string, nm *metrics.NodeMetrics, volumes []model.NodeVolume, outside bool) model.HostHealth {
	out := model.HostHealth{Reader: readerOf(nm, outside), Tone: model.ToneUnknown, Disks: []model.DiskHealth{}, Arrays: []model.SoftArrayHealth{}, Pools: []model.PoolHealth{}}
	h := nm.Health
	if h == nil {
		return out
	}
	out.RestUnread = h.RestUnread
	now := time.Now()
	recordOf := func(string, string) *record { return nil }
	if b != nil {
		b.mu.Lock()
		defer b.mu.Unlock()
		now = b.now()
		recordOf = func(name, device string) *record {
			if device == "" {
				return b.records[itemKey{clusterID, nm.NodeName, name}]
			}
			for key, r := range b.records {
				if key.clusterID == clusterID && key.host == nm.NodeName && r.Part == model.HealthPartDisk && r.Device == device && r.missing.IsZero() {
					return r
				}
			}
			return nil
		}
	}
	for i := range h.Disks {
		d := &h.Disks[i]
		r := recordOf("", d.Device)
		if r != nil && (r.Model != d.Model || r.Size != d.SizeBytes) { // 刚换了一块，还没有轮到记
			r = nil
		}
		one := diskView(d, r, now)
		one.Reused = one.ReadAt != nil && (h.Reader == metrics.DiskReaderStopped || now.Sub(*d.ReadAt) > metrics.DiskReaderSilentFor)
		for j := range volumes {
			if metrics.BlockDevice(volumes[j].Device) == d.Device {
				one.Mounts = append(one.Mounts, volumes[j].Mount)
			}
		}
		out.Disks = append(out.Disks, one)
		mention(&out, model.HealthNote{Part: model.HealthPartDisk, Name: d.Device, Model: d.Model}, one.Tone, one.Findings)
	}
	slices.SortStableFunc(out.Disks, func(a, b model.DiskHealth) int {
		return cmp.Or(cmp.Compare(toneRank(a.Tone), toneRank(b.Tone)), strings.Compare(a.Device, b.Device))
	})
	for i := range h.Arrays {
		found := recordOf(h.Arrays[i].Name, "").findings(arrayFacts(&h.Arrays[i]))
		out.Arrays = append(out.Arrays, model.SoftArrayHealth{SoftArray: h.Arrays[i], Tone: worst(found), Findings: found})
		mention(&out, model.HealthNote{Part: model.HealthPartArray, Name: h.Arrays[i].Name}, worst(found), found)
	}
	for i := range h.Pools {
		found := recordOf(poolPrefix+h.Pools[i].Name, "").findings(poolFacts(&h.Pools[i]))
		out.Pools = append(out.Pools, model.PoolHealth{StoragePool: h.Pools[i], Tone: worst(found), Findings: found})
		mention(&out, model.HealthNote{Part: model.HealthPartPool, Name: h.Pools[i].Name}, worst(found), found)
	}
	if h.Memory != nil {
		r := recordOf(memoryItem, "")
		found := r.findings(memoryFacts(r))
		out.Memory = &model.MemoryHealth{MemoryErrors: *h.Memory, Tone: worst(found), Findings: found}
		mention(&out, model.HealthNote{Part: model.HealthPartMemory}, worst(found), found)
	}
	return out
}

// mention 清单、首页点不点它的名：要紧的都点；一直就这样又不要紧的、几个没有再变多的坏扇区不点
func mention(h *model.HostHealth, note model.HealthNote, tone model.Tone, found []model.HealthFinding) {
	if tone != model.ToneUnknown && h.Tone == model.ToneUnknown {
		h.Tone = model.ToneOK
	}
	if len(found) == 0 || found[0].Tone != model.ToneCrit && found[0].Known {
		return
	}
	note.Finding = found[0]
	switch {
	case h.Worst == nil:
		h.Worst = &note
	case toneRank(note.Finding.Tone) < toneRank(h.Worst.Finding.Tone):
		note.More = h.Worst.More + 1
		h.Worst = &note
	default:
		h.Worst.More++
	}
	h.Tone = h.Worst.Finding.Tone
}

func worst(found []model.HealthFinding) model.Tone {
	if len(found) == 0 {
		return model.ToneOK
	}
	return found[0].Tone // 要紧的在前
}

func readerOf(nm *metrics.NodeMetrics, outside bool) model.HealthReader {
	pick := func(state model.HealthReaderState, machine, node model.HealthFix) model.HealthReader {
		if outside {
			return model.HealthReader{State: state, Fix: machine}
		}
		return model.HealthReader{State: state, Fix: node}
	}
	switch {
	case !nm.OnLinux():
		return model.HealthReader{State: model.HealthReaderNotLinux}
	case nm.Health == nil:
		return model.HealthReader{State: model.HealthReaderOldStation, Fix: model.HealthFixUpdateStation}
	}
	switch state := model.HealthReaderState(nm.Health.Reader); state {
	case model.HealthReaderSilent:
		return pick(state, model.HealthFixRerunInstall, model.HealthFixEnableChart)
	case model.HealthReaderNotInstalled:
		return pick(state, model.HealthFixRerunInstall, model.HealthFixCheckReader)
	case model.HealthReaderStopped:
		return pick(state, model.HealthFixCheckTimer, model.HealthFixCheckReader)
	default:
		return model.HealthReader{State: state}
	}
}

func diskView(d *metrics.DiskHealth, r *record, now time.Time) model.DiskHealth {
	out := model.DiskHealth{Device: d.Device, Model: d.Model, Kind: d.Kind, SizeBytes: d.SizeBytes, Mounts: []string{}, Tone: model.ToneUnknown, Findings: []model.HealthFinding{},
		Unread: model.DiskUnread(d.Unread), WrittenBytes: d.WrittenBytes, ReadBytes: d.ReadBytes, Celsius: d.Celsius, Reallocated: d.Reallocated, Pending: d.Pending, Uncorrectable: d.Uncorrectable,
		PowerOnHours: d.PowerOnHours, Wear: wearOf(d.Kind, nil, d)}
	if d.ReadAt == nil {
		return out
	}
	percent := func(share *float64) *float64 {
		if share == nil {
			return nil
		}
		return new(round1(*share * 100))
	}
	out.SpareLeftPct, out.SpareLimitPct = percent(d.SpareLeft), percent(d.SpareLimit)
	out.ReadAt = new(d.ReadAt.UTC())
	if r != nil {
		out.Wear, out.WrittenDayBytes = wearOf(d.Kind, r.Points, d), writtenPerDay(r.Points, pointOf(d), now)
	}
	out.Findings = r.findings(diskFacts(d, r))
	out.Tone = worst(out.Findings)
	return out
}
