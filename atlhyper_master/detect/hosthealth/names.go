package hosthealth

import (
	"cmp"
	"slices"
	"strconv"
	"strings"

	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model_v3/metrics"
)

// namesOf 这几块盘各是记录里的哪一块。没有序列号可认：型号与大小一样的几块里，开机小时数、写入量只会变大，
// 名字对得上就照名字；有一块对不上（重启之后 sda、sdb 对调了），整组按最接近的认。都不像的是新的一块
func (b *Book) namesOf(clusterID, host string, disks []metrics.DiskHealth) []string {
	out := make([]string, len(disks))
	taken := map[string]bool{}
	candidates := map[string]*record{}
	for key, r := range b.records {
		if key.clusterID == clusterID && key.host == host && r.Part == model.HealthPartDisk {
			candidates[key.name] = r
		}
	}
	type pair struct {
		disk    int
		name    string
		hours   int64
		written float64
		renamed bool
		group   string
	}
	var pairs []pair
	mixed := map[string]bool{} // 型号、大小一样的那一组里有名字对不上的
	group := func(model string, size int64) string { return model + "/" + strconv.FormatInt(size, 10) }
	for i := range disks {
		d := &disks[i]
		for name, r := range candidates {
			if r.Model != d.Model || r.Size != d.SizeBytes {
				continue
			}
			p := pair{disk: i, name: name, renamed: r.Device != d.Device, group: group(d.Model, d.SizeBytes)}
			if n := len(r.Points); n > 0 && d.ReadAt != nil {
				last := r.Points[n-1]
				if last.Hours != nil && d.PowerOnHours != nil {
					p.hours = *d.PowerOnHours - *last.Hours
				}
				if last.Written != nil && d.WrittenBytes != nil {
					p.written = *d.WrittenBytes - *last.Written
				}
				if p.hours < 0 || p.written < 0 || last.Used != nil && d.EnduranceUsed != nil && *d.EnduranceUsed < *last.Used {
					mixed[p.group] = mixed[p.group] || !p.renamed
					continue
				}
			}
			pairs = append(pairs, p)
		}
	}
	slices.SortFunc(pairs, func(a, b pair) int {
		if a.group != b.group {
			return strings.Compare(a.group, b.group)
		}
		closest := cmp.Or(cmp.Compare(a.hours, b.hours), cmp.Compare(a.written, b.written))
		same := 0
		if a.renamed != b.renamed {
			if same = -1; a.renamed {
				same = 1
			}
		}
		if mixed[a.group] {
			return cmp.Or(closest, same, strings.Compare(a.name, b.name), cmp.Compare(a.disk, b.disk))
		}
		return cmp.Or(same, closest, strings.Compare(a.name, b.name), cmp.Compare(a.disk, b.disk))
	})
	for _, p := range pairs {
		if out[p.disk] == "" && !taken[p.name] {
			out[p.disk], taken[p.name] = p.name, true
		}
	}
	for i := range disks {
		for n := 2; out[i] == ""; n++ { // 换上来的新盘，名字被原来那一块占着
			name := disks[i].Device
			if n > 2 {
				name += "~" + strconv.Itoa(n-1)
			}
			if r := candidates[name]; !taken[name] && (r == nil || len(r.Points) == 0) {
				out[i], taken[name] = name, true
			}
		}
	}
	return out
}
