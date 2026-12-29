package containers

import (
	"regexp"
	"slices"
	"time"

	"AtlHyper/atlhyper_master_v2/machines/items"
	"AtlHyper/model_v3/machine"
)

const (
	// notSeen 在跑的里这么久没有它，说它停了：一分钟看一次，偶尔漏看一次的不算
	notSeen = 150 * time.Second
	// GoneAfter 停了这么久还没有起来，才当成停下来了；这之前又起来的当成一直在跑
	GoneAfter = 5 * time.Minute
	// changedSlack 停下来时它的目录会变。最后一次看到它在跑之后没有变过的，不是停了，是 Docker 那边答不上来
	changedSlack = 2 * time.Minute
	// ComposeRan、OtherRan 跑过这么久才当成平时开着的。写在 compose 里的多半是服务；单独起的说不准，要跑满一天
	ComposeRan = 10 * time.Minute
	OtherRan   = 24 * time.Hour
	// togetherWithin 前后差不到这么久停的，算一起停的
	togetherWithin = 5 * time.Minute
	// keptStays 记得前几回；shortStays 前几回里有这么多回都不满一天，就当成来来去去的
	keptStays  = 8
	shortStays = 2
)

// Why 停了却不提醒的原因
type Why string

const (
	WhyOneOff       Why = "one_off"        // compose run 起的一次性的
	WhyUnnamed      Why = "unnamed"        // 没有起名字的（Docker 自己编的名字）
	WhyShort        Why = "short"          // 才跑了一会儿
	WhyComesAndGoes Why = "comes_and_goes" // 平时就来来去去
	WhyTogether     Why = "together"       // 同一组的一起停的
	WhyReboot       Why = "reboot"         // 机器重启之后没有起来
)

// Stopped 停了
type Stopped struct {
	At time.Time `json:"at"` // 什么时候停的
	// Settled 停了 GoneAfter 还没有起来；这时才定 Why，之后不再改
	Settled bool `json:"settled,omitempty"`
	Why     Why  `json:"why,omitempty"`     // 停了却不提醒的原因；要提醒的为空
	Removed bool `json:"removed,omitempty"` // 停了之后删掉了
}

// dockerNames Docker 给没起名字的容器编的：形容词_姓，撞了再加数字
var dockerNames = regexp.MustCompile(`^[a-z]+_[a-z]+\d*$`)

func unnamed(c machine.Container) bool { return c.Project == "" && dockerNames.MatchString(c.Name) }

// absent 这一次没有看到它在跑：什么时候停的、还在不在。说不出来时 ok 为假
func absent(r Record, seen *machine.Containers) (stopped Stopped, ok bool) {
	i := slices.IndexFunc(seen.Stopped, func(s machine.StoppedContainer) bool { return s.ID == r.Last.ID })
	switch {
	case i < 0 && seen.Partial:
		return Stopped{}, false
	case i < 0:
		return Stopped{At: r.At, Removed: true}, seen.At.Sub(r.At) >= notSeen
	}
	changed := seen.Stopped[i].ChangedAt
	if changed.Before(r.At.Add(-changedSlack)) {
		return Stopped{}, false
	}
	if changed.Before(r.At) || changed.After(seen.At) {
		changed = r.At
	}
	return Stopped{At: changed}, seen.At.Sub(r.At) >= notSeen
}

// whyQuiet 停下来的 e 不提醒的原因；要提醒的为空。others 是同一台机器上别的，stops 是没有在跑的各自什么时候停的
func whyQuiet(e items.Entry[Record], stoppedAt, bootedAt time.Time, others []items.Entry[Record], stops map[items.Ref]time.Time) Why {
	r, ran := e.State, stoppedAt.Sub(e.State.Since)
	switch {
	case r.Last.OneOff:
		return WhyOneOff
	case unnamed(r.Last):
		return WhyUnnamed
	case bootedAt.After(r.At):
		return WhyReboot
	case ran < ComposeRan || r.Last.Project == "" && ran < OtherRan:
		return WhyShort
	case ran < OtherRan && len(slices.DeleteFunc(slices.Clone(r.Before), func(s Stay) bool { return s.To.Sub(s.From) >= OtherRan })) >= shortStays:
		return WhyComesAndGoes
	case stoppedTogether(e, stoppedAt, others, stops, true), stoppedTogether(e, stoppedAt, others, stops, false):
		return WhyTogether
	}
	return ""
}

// stoppedTogether 同一组（同一个 compose 项目，或整台机器）里一个在跑的都没有了，而且有别的与它前后脚停
func stoppedTogether(e items.Entry[Record], stoppedAt time.Time, others []items.Entry[Record], stops map[items.Ref]time.Time, sameProject bool) bool {
	if sameProject && e.State.Last.Project == "" {
		return false
	}
	found := false
	for _, other := range others {
		if other.Ref == e.Ref || sameProject && other.State.Last.Project != e.State.Last.Project {
			continue
		}
		at, stopped := stops[other.Ref]
		if !stopped {
			return false
		}
		if at.Sub(stoppedAt).Abs() <= togetherWithin {
			found = true
		}
	}
	return found
}
