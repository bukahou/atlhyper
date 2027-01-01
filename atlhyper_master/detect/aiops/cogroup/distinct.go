package cogroup

import "time"

// of 凑起数时算哪一个对象
func (o *Opened) of() string {
	if o.Workload != "" {
		return o.Workload
	}
	return o.Subject
}

// distinct 这几起一共是几个对象的
func distinct(members []*Opened) int {
	seen := map[string]bool{}
	for _, m := range members {
		seen[m.of()] = true
	}
	return len(seen)
}

func absDuration(d time.Duration) time.Duration {
	if d < 0 {
		return -d
	}
	return d
}
