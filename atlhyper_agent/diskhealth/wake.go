package diskhealth

import "time"

// asker 真的去问盘
type asker interface {
	// awake 盘醒没醒着。问这一句不会叫醒它
	awake(path string) (bool, error)
	// ata、nvme 读它的健康；已经知道它醒着
	ata(d drive) (*Health, string, Reason)
	nvme(d drive) (*Health, Reason)
}

// look 看一块盘：该问的问，不该问的沿用上一次的
func look(d drive, before Disk, ask asker, now time.Time) Disk {
	if d.Unread != "" {
		return d.Disk
	}
	if d.Kind == NVMe { // 没有会停转的东西
		health, reason := ask.nvme(d)
		return d.with(health, reason, now)
	}
	seen := before.Health != nil && before.Model != "" && before.Bytes == d.Bytes
	// 重启之后内核从头数，数出来与上一次一样的机会极小；真撞上也只是晚一个小时
	if d.suspended || d.Kind == HDD && seen && before.Used == d.Used {
		return d.asBefore(before, seen)
	}
	awake, err := ask.awake(d.path)
	switch {
	case err != nil && d.Kind == HDD:
		d.Unread = Unsure // 说不清睡没睡的不读：读了可能就叫醒它
		return d.Disk
	case err == nil && !awake:
		return d.asBefore(before, seen)
	}
	health, model, reason := ask.ata(d)
	if model != "" {
		d.Model = model // /sys 里的只有前 16 个字
	}
	return d.with(health, reason, now)
}

func (d drive) with(health *Health, reason Reason, now time.Time) Disk {
	d.Health, d.Unread = health, reason
	if health != nil {
		d.ReadAt = now
	}
	return d.Disk
}

// asBefore 沿用上一次的，连同那时是几点、那时的读写次数
func (d drive) asBefore(before Disk, seen bool) Disk {
	if !seen {
		d.Unread, d.Asleep = NeverAwake, true
		return d.Disk
	}
	before.Device, before.Asleep = d.Device, true
	return before
}

// 一块盘最多等多久。库里一条命令最多等 20 秒，一块盘三到六条
const answerWithin = 2 * time.Minute

// round 一遍一遍地读
type round struct {
	places Places
	ask    asker
	within time.Duration
	stuck  map[string]chan Disk // 上一遍问了还没有回来的：再问也是卡在同一处
}

func newRound(p Places, ask asker) *round {
	return &round{places: p, ask: ask, within: answerWithin, stuck: map[string]chan Disk{}}
}

// once 读一遍，写下来
func (r *round) once(now time.Time) error {
	drives, err := findDrives(r.places)
	if err != nil {
		return err
	}
	last, err := ReadReport(r.places.Report)
	if err != nil {
		last = Report{} // 第一次；坏了的也不要，这一遍重新写
	}
	before := map[string]Disk{}
	for _, disk := range last.Disks {
		before[disk.Device] = disk
	}
	report := Report{At: now.UTC().Truncate(time.Second), Disks: make([]Disk, 0, len(drives))}
	for _, d := range drives {
		report.Disks = append(report.Disks, r.lookWithin(d, before[d.Device], report.At))
	}
	return report.write(r.places.Report)
}

// lookWithin 卡在内核里的命令停不掉，只能不等它
func (r *round) lookWithin(d drive, before Disk, now time.Time) Disk {
	answer := r.stuck[d.Device]
	if answer == nil {
		answer = make(chan Disk, 1)
		go func(d drive) { answer <- look(d, before, r.ask, now) }(d) // 自己的一份：不等它之后，这边还要写 d
	}
	select {
	case disk := <-answer:
		delete(r.stuck, d.Device)
		return disk
	case <-time.After(r.within):
		r.stuck[d.Device] = answer
		d.Unread = NoAnswer
		return d.Disk
	}
}
