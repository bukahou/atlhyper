package middlewaretroubles

import (
	"slices"
	"strings"
	"time"

	"AtlHyper/atlhyper_master/middleware/middlewarehealth"
	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model_v3/middleware"
)

// record 一套记着什么。键是「代号/轻重」：内存、连接先黄后红，红的那一档另外算连着多久
type record struct {
	// Told 在说的，从什么时候起；Always 头一次看见时就是黄的，只在页面上说。两种都要没有了满 MiddlewareBackAfter 才拿掉
	Told   map[string]time.Time `json:"told,omitempty"`
	Always map[string]bool      `json:"always,omitempty"`
	// Learned 头一次看过一遍了：之后才黄的都算新的
	Learned bool `json:"learned"`

	pending map[string]time.Time // 有了、还没有满 MiddlewareTellAfter 的，从什么时候起
	away    map[string]time.Time // Told、Always 里这一阵没有的，从什么时候起
	firstAt time.Time
	missing time.Time // 从什么时候起这一套不在 Station 报的里面
	saved   string    // 库里现在的样子
}

// changes 说的本来就是和平时、和之前比：头一次看见时已经这样的也不算「一直就这样」
var changes = []string{middleware.StateUnreachable, model.MiddlewareStatusEvicting, model.MiddlewareStatusAccountStopped}

// onPageOnly 只标在页面上、不提醒的：从的落后几分钟多半是在补一大笔写入，自己会跟上
var onPageOnly = []string{middleware.StateNotRunning, model.MiddlewareStatusBehind}

// afterWorking 这几种只有原来好好的才算事，说的是哪一样
var afterWorking = map[string]string{middleware.StateUnreachable: middleware.StateUnreachable, middleware.StateAccountRejected: model.MiddlewareStatusAccountStopped}

// withoutAccount 不用账号、还没有给账号的几种状态：到了这里就谈不上账号对不对
var withoutAccount = []string{middleware.StateNeedsAccount, middleware.StateNeedsPassword}

func levelKey(code string, tone model.Tone) string { return code + "/" + string(tone) }

// levelsOf 这一样现在到了哪几档：红的也过了黄的那条线
func levelsOf(f aiops.MiddlewareFact) []string {
	keys := []string{levelKey(f.Code, model.Tone(f.Tone))}
	if f.Tone == string(model.ToneCrit) && model.MiddlewareWarnsToo(f.Code) {
		keys = append(keys, levelKey(f.Code, model.ToneWarn))
	}
	return keys
}

func (rec *record) told(code string) bool {
	return !rec.Told[levelKey(code, model.ToneWarn)].IsZero() || !rec.Told[levelKey(code, model.ToneCrit)].IsZero()
}

// saying 这一样现在说不说：从什么时候起（零 = 不说）、到没到要紧
func (rec *record) saying(f aiops.MiddlewareFact) (since time.Time, crit bool) {
	for _, key := range levelsOf(f) {
		if at := rec.Told[key]; !at.IsZero() {
			return at, strings.HasSuffix(key, "/"+string(model.ToneCrit))
		}
	}
	return time.Time{}, false
}

// note 记下这一轮。在说的里面有这一轮读不到数的时 blind 为真：不当成好了
func (rec *record) note(src *middleware.System, facts []aiops.MiddlewareFact, now time.Time) (blind bool) {
	if rec.Told == nil {
		rec.Told = map[string]time.Time{}
	}
	if rec.Always == nil {
		rec.Always = map[string]bool{}
	}
	if rec.pending == nil {
		rec.pending, rec.away, rec.firstAt = map[string]time.Time{}, map[string]time.Time{}, now
	}
	rec.missing = time.Time{}
	here := map[string]bool{}
	for _, f := range facts {
		for _, key := range levelsOf(f) {
			here[key] = true
			delete(rec.away, key)
			if !rec.Told[key].IsZero() || rec.Always[key] {
				continue
			}
			if !rec.Learned && strings.HasSuffix(key, "/"+string(model.ToneWarn)) && !slices.Contains(changes, f.Code) {
				rec.Always[key] = true
				continue
			}
			since, waiting := rec.pending[key]
			if !waiting {
				rec.pending[key] = now
			} else if now.Sub(since) >= model.MiddlewareTellAfter {
				rec.Told[key] = since
				delete(rec.pending, key)
			}
		}
	}
	for key := range rec.pending {
		if !here[key] {
			delete(rec.pending, key)
		}
	}
	calm := func(key string) bool { // 没有了满 MiddlewareBackAfter；中间看不到的重新算
		if here[key] {
			return false
		}
		if unreadable(src, strings.Split(key, "/")[0]) {
			delete(rec.away, key)
			return false
		}
		if rec.away[key].IsZero() {
			rec.away[key] = now
		}
		return now.Sub(rec.away[key]) >= model.MiddlewareBackAfter
	}
	for key := range rec.Told {
		if calm(key) {
			delete(rec.Told, key)
			delete(rec.away, key)
		} else if !here[key] && rec.away[key].IsZero() {
			blind = true
		}
	}
	for key := range rec.Always {
		if calm(key) {
			delete(rec.Always, key)
			delete(rec.away, key)
		}
	}
	rec.Learned = rec.Learned || allRead(src) || now.Sub(rec.firstAt) >= learnAtMost
	return blind
}

// allRead 该有的数都到了
func allRead(src *middleware.System) bool {
	pd := false
	for i := range src.Instances {
		one := &src.Instances[i]
		if one.State == middleware.StateNoData || one.State == middleware.StateUnknown {
			return false
		}
		pd = pd || one.Role == middleware.RolePD
	}
	return !pd || src.Storage != nil
}

// storageCodes 看整套的容量才知道的几样
var storageCodes = []string{model.MiddlewareStatusStoresDown, model.MiddlewareStatusStoresDisconnected, model.MiddlewareStatusLowSpace, model.MiddlewareStatusReplicasMissing}

// unreadable 这一样现在看不到：原来有数的实例没有数了。从来没有给过数的实例不影响
func unreadable(src *middleware.System, code string) bool {
	if slices.Contains(storageCodes, code) {
		return src.Storage == nil
	}
	for i := range src.Instances {
		one := &src.Instances[i]
		if one.State == middleware.StateOK || one.LastSeenAt == nil {
			continue
		}
		if code == model.MiddlewareStatusAccountStopped && slices.Contains(withoutAccount, one.State) {
			continue
		}
		answers := slices.Contains(connectable, one.State)
		if code != middleware.StateUnreachable || !answers { // 要密码也是连得上了
			return true
		}
	}
	return false
}

// factsOf 会提醒的几样，每样一条，写最要紧的那个实例。Pod 没有在跑由容器、工作负载的检测说；从来没有连上过的不说，除非已经在说它连不上了
func factsOf(src *middleware.System, told func(code string) bool) (out []aiops.MiddlewareFact) {
	findings := middlewarehealth.Judge(src).Findings
	for i := range src.Instances {
		one := &src.Instances[i]
		// Station 重启过，不记得它原来收得到、连得上了：在说的接着说
		if code := afterWorking[one.State]; code != "" && one.LastSeenAt == nil && told(code) {
			findings = append(findings, model.MiddlewareFinding{Code: code, Tone: model.ToneWarn, Pod: one.Pod})
		}
	}
	for _, f := range findings {
		if slices.Contains(onPageOnly, f.Code) {
			continue
		}
		if at := slices.IndexFunc(out, func(o aiops.MiddlewareFact) bool { return o.Code == f.Code }); at >= 0 {
			one := &out[at]
			one.Instances++
			if worse(f, one) {
				one.Pod, one.Value, one.Limit, one.Pct, one.Seconds = f.Pod, f.Value, f.Limit, f.Pct, f.Seconds
			}
			continue
		}
		fact := aiops.MiddlewareFact{Code: f.Code, Tone: string(f.Tone), Pod: f.Pod, Value: f.Value, Limit: f.Limit, Pct: f.Pct, Seconds: f.Seconds}
		if f.Pod != "" {
			fact.Instances = 1
		}
		out = append(out, fact)
	}
	return out
}

// worse 同一样不对，f 比已经写下的更严重：占得更满，没有占几成的看数大小
func worse(f model.MiddlewareFinding, than *aiops.MiddlewareFact) bool {
	bigger := func(a, b *float64) bool { return a != nil && (b == nil || *a > *b) }
	if f.Pct != nil || than.Pct != nil {
		return bigger(f.Pct, than.Pct)
	}
	return bigger(f.Value, than.Value)
}

// connectable 没有数、但答了话的：不是连不上
var connectable = []string{
	middleware.StateRefused, middleware.StateFull, middleware.StateNeedsPassword, middleware.StateNeedsAccount,
	middleware.StateAccountRejected, middleware.StateAccountInvalid, middleware.StateNeedsRestart, middleware.StateAccountPending,
}
