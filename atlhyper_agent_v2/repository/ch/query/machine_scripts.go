// machine_scripts.go 外面机器上的脚本：systemd 定时器的（node-exporter 给上一次触发的时刻与单元现在的状态），
// 与 cron 里加了 atlhyper-run 的（它自己写下的几个数）。一次抓取里的各个数是同一个时刻，按它对在一起。

package query

import (
	"cmp"
	"context"
	"fmt"
	"math"
	"slices"
	"strings"
	"sync"
	"time"

	"AtlHyper/atlhyper_agent_v2/repository"
	"AtlHyper/atlhyper_agent_v2/sdk"
	"AtlHyper/model_v3/machine"
	"AtlHyper/model_v3/metrics"
)

const (
	// scriptsNow 每次都查的一段：现在有哪些脚本、最近几次怎样
	scriptsNow = 10 * time.Minute
	// scriptsBefore 隔 scriptsBeforeEvery 往回多查这么久：机器断了一阵补传来的、Master 不在时跑的
	scriptsBefore      = 26 * time.Hour
	scriptsBeforeEvery = 10 * time.Minute
	// scriptsPerMachine 一台机器最多看多少个脚本；再多的不看，机器送来什么都不能把快照撑大
	scriptsPerMachine = 200
	// runsPerScript 往回查时一个脚本最多带几次
	runsPerScript = 1600
	// triggerSettle 触发之后这么久之内抓到的状态可能还是上一次的：先读各单元的状态，再读上一次触发的时刻，触发正好落在中间。
	// 不能长：每分钟一次的与一分钟一次的抓取对得上拍子，每次都落在里面就一直说不出成没成
	triggerSettle = 500 * time.Millisecond
)

// machineSamples 外面的机器在 since 之内的这几样瞬时值；machineSamplesIn 从 table 里取
func machineSamples(since time.Duration, names ...string) string {
	return machineSamplesIn("otel_metrics_gauge", since, names...)
}

func machineSamplesIn(table string, since time.Duration, names ...string) string {
	return fmt.Sprintf(`
			FROM %s
			WHERE ServiceName = '%s' AND MetricName IN ('%s')
			  AND TimeUnix >= now() - INTERVAL %d SECOND
			  AND startsWith(ResourceAttributes['net.host.name'], '%s')`,
		table, machine.ServiceName, strings.Join(names, "', '"), int64(since.Seconds()), machine.HostPrefix)
}

// timerRunsQuery 各定时器的每一次触发：那一次最后看到时服务是什么状态、定时器自己是什么状态。states 为假时不看状态
func timerRunsQuery(since time.Duration, states bool) string {
	names := []string{metrics.MetricTimerLastTrigger}
	if states {
		names = append(names, metrics.MetricUnitState)
	}
	return fmt.Sprintf(`
		SELECT host, unit, trigger, max(t) AS seen, argMax(service, t), argMax(kind, t), argMax(timer, t)
		FROM (
			SELECT ResourceAttributes['net.host.name'] AS host, replaceRegexpOne(Attributes['name'], '[.](timer|service)$', '') AS unit, TimeUnix AS t,
			       maxIf(Value, MetricName = '%[1]s') AS trigger,
			       anyIf(Attributes['state'], MetricName = '%[2]s' AND Value = 1 AND endsWith(Attributes['name'], '.service')) AS service,
			       anyIf(Attributes['type'], MetricName = '%[2]s' AND Value = 1 AND endsWith(Attributes['name'], '.service')) AS kind,
			       anyIf(Attributes['state'], MetricName = '%[2]s' AND Value = 1 AND endsWith(Attributes['name'], '.timer')) AS timer%[3]s
			GROUP BY host, unit, t
			HAVING countIf(MetricName = '%[1]s') > 0
		)
		GROUP BY host, unit, trigger
		ORDER BY host, unit, trigger DESC
		LIMIT %[4]d BY host, unit
		LIMIT %[5]d
	`, metrics.MetricTimerLastTrigger, metrics.MetricUnitState, machineSamples(since, names...), runsPerScript, scriptsPerMachine*runsPerScript)
}

// cronRunsQuery atlhyper-run 记下的每一次：开始、用了多久、退出码、什么时候跑完；还有那时最近一次开始是什么时候
func cronRunsQuery(since time.Duration) string {
	return fmt.Sprintf(`
		SELECT host, script, user, run, max(t) AS seen, argMax(started, t), argMax(finished, t), argMax(duration, t), argMax(code, t)
		FROM (
			SELECT ResourceAttributes['net.host.name'] AS host, Attributes['script'] AS script, Attributes['user'] AS user, TimeUnix AS t,
			       maxIf(Value, MetricName = '%s') AS started,
			       maxIf(Value, MetricName = '%s') AS run,
			       maxIf(Value, MetricName = '%s') AS finished,
			       maxIf(Value, MetricName = '%s') AS duration,
			       maxIf(Value, MetricName = '%s') AS code%s
			GROUP BY host, script, user, t
		)
		GROUP BY host, script, user, run
		ORDER BY host, script, user, run DESC
		LIMIT %d BY host, script, user
		LIMIT %d
	`, metrics.MetricScriptStarted, metrics.MetricScriptRunStart, metrics.MetricScriptFinished, metrics.MetricScriptDuration, metrics.MetricScriptExitCode,
		machineSamples(since, metrics.MetricScriptStarted, metrics.MetricScriptRunStart, metrics.MetricScriptFinished, metrics.MetricScriptDuration, metrics.MetricScriptExitCode),
		runsPerScript, scriptsPerMachine*runsPerScript)
}

type machineScriptRepository struct {
	client sdk.ClickHouseClient
	now    func() time.Time

	mu       sync.Mutex
	beforeAt time.Time // 上一次往回多查是什么时候
}

// NewMachineScriptRepository 外面机器上的脚本
func NewMachineScriptRepository(client sdk.ClickHouseClient) repository.MachineScriptRepository {
	return &machineScriptRepository{client: client, now: time.Now}
}

type scriptKey struct {
	machine string
	kind    machine.ScriptKind
	user    string
	name    string
}

// ListMachineScripts 见 repository.MachineScriptRepository
func (r *machineScriptRepository) ListMachineScripts(ctx context.Context) ([]machine.Script, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	found := map[scriptKey]*machine.Script{}
	if err := r.timers(ctx, found, scriptsNow, true); err != nil {
		return nil, err
	}
	if err := r.cron(ctx, found, scriptsNow); err != nil {
		return nil, err
	}
	if now := r.now(); len(found) > 0 && now.Sub(r.beforeAt) >= scriptsBeforeEvery {
		earlier := map[scriptKey]*machine.Script{}
		if err := r.timers(ctx, earlier, scriptsBefore, false); err != nil {
			return nil, err
		}
		if err := r.cron(ctx, earlier, scriptsBefore); err != nil {
			return nil, err
		}
		for key, s := range found {
			if older := earlier[key]; older != nil {
				s.Runs = mergeRuns(older.Runs, s.Runs)
			}
		}
		r.beforeAt = now
	}
	out := make([]machine.Script, 0, len(found))
	for _, s := range found {
		out = append(out, *s)
	}
	slices.SortFunc(out, func(a, b machine.Script) int {
		return cmp.Or(strings.Compare(a.Machine, b.Machine), strings.Compare(string(a.Kind), string(b.Kind)), strings.Compare(a.Name, b.Name), strings.Compare(a.User, b.User))
	})
	return firstPerMachine(out), nil
}

// firstPerMachine 每台机器最多 scriptsPerMachine 个；list 按机器排好
func firstPerMachine(list []machine.Script) []machine.Script {
	kept := map[string]int{}
	return slices.DeleteFunc(list, func(s machine.Script) bool {
		kept[s.Machine]++
		return kept[s.Machine] > scriptsPerMachine
	})
}

func scriptOf(found map[scriptKey]*machine.Script, key scriptKey) *machine.Script {
	s := found[key]
	if s == nil {
		s = &machine.Script{Machine: key.machine, Kind: key.kind, Name: key.name, User: key.user, Runs: []machine.ScriptRun{}}
		found[key] = s
	}
	return s
}

func (r *machineScriptRepository) timers(ctx context.Context, found map[scriptKey]*machine.Script, since time.Duration, states bool) error {
	rows, err := r.client.Query(ctx, timerRunsQuery(since, states))
	if err != nil {
		return fmt.Errorf("query timers of machines: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var host, unit, service, kind, timer string
		var trigger float64
		var seen time.Time
		if err := rows.Scan(&host, &unit, &trigger, &seen, &service, &kind, &timer); err != nil {
			return err
		}
		name, ok := machine.NameOfHost(host)
		if !ok || !machine.ValidItemName(unit) {
			continue
		}
		s := scriptOf(found, scriptKey{machine: name, kind: machine.ScriptTimer, name: unit})
		newest := seen.After(s.At)
		if newest {
			s.At, s.Paused = seen, timer != "" && timer != "active"
		}
		start, ok := momentOf(trigger)
		if !ok {
			continue // 开机之后还没有触发过
		}
		result := timerResult(service, kind, start, seen)
		if !newest && result == machine.RunRunning {
			result = machine.RunUnknown // 又触发过一次了，这一次什么时候跑完、成没成没有看到
		}
		s.Runs = append(s.Runs, machine.ScriptRun{Start: start, Result: result})
	}
	sortRuns(found)
	return rows.Err()
}

// timerResult 定时器触发的那一次怎样了：看它的服务现在是什么状态
func timerResult(service, kind string, start, seen time.Time) machine.RunResult {
	switch {
	case service == "":
		return machine.RunUnknown // 触发的是别的名字的单元，或没有看状态
	case seen.Sub(start) < triggerSettle:
		return machine.RunRunning
	case service == "failed":
		return machine.RunFailed
	case service == "inactive", service == "active" && kind == "oneshot": // 跑完之后留着 active 的（RemainAfterExit）
		return machine.RunOK
	}
	return machine.RunRunning
}

func (r *machineScriptRepository) cron(ctx context.Context, found map[scriptKey]*machine.Script, since time.Duration) error {
	rows, err := r.client.Query(ctx, cronRunsQuery(since))
	if err != nil {
		return fmt.Errorf("query runs of machines: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var host, script, user string
		var run, started, finished, duration, code float64
		var seen time.Time
		if err := rows.Scan(&host, &script, &user, &run, &seen, &started, &finished, &duration, &code); err != nil {
			return err
		}
		name, ok := machine.NameOfHost(host)
		if !ok || !machine.ValidItemName(script) || !machine.ValidItemName(user) {
			continue
		}
		s := scriptOf(found, scriptKey{machine: name, kind: machine.ScriptCron, name: script, user: user})
		newest := seen.After(s.At)
		if newest {
			s.At = seen
		}
		if start, ok := momentOf(run); ok {
			one := machine.ScriptRun{Start: start, Result: machine.RunOK}
			if code != 0 {
				one.Result = machine.RunFailed
			}
			if duration >= 0 && duration < math.MaxInt32 && math.Abs(code) < 1<<20 {
				seconds, exit := int64(duration), int(code)
				one.Seconds, one.ExitCode = &seconds, &exit
			}
			s.Runs = append(s.Runs, one)
		}
		// 最近一次开始比最近一次跑完还晚：还在跑。叠着跑的，后开始的先跑完也算跑完了
		if start, ok := momentOf(started); ok && newest && started > finished {
			s.Runs = append(s.Runs, machine.ScriptRun{Start: start, Result: machine.RunRunning})
		}
	}
	sortRuns(found)
	return rows.Err()
}

// momentOf 秒数换成时刻；0、离谱的数不算
func momentOf(seconds float64) (time.Time, bool) {
	if !(seconds >= 1 && seconds < 1<<40) {
		return time.Time{}, false
	}
	whole, part := math.Modf(seconds)
	return time.Unix(int64(whole), int64(part*1e9)).UTC().Truncate(time.Millisecond), true
}

func sortRuns(found map[scriptKey]*machine.Script) {
	for _, s := range found {
		slices.SortStableFunc(s.Runs, func(a, b machine.ScriptRun) int { return a.Start.Compare(b.Start) })
	}
}

// mergeRuns 两段合起来，旧的在前；同一次两边都有的用 recent 的
func mergeRuns(older, recent []machine.ScriptRun) []machine.ScriptRun {
	out := slices.Clone(recent)
	for _, run := range older {
		if !slices.ContainsFunc(recent, func(r machine.ScriptRun) bool { return r.Start.Equal(run.Start) }) {
			out = append(out, run)
		}
	}
	slices.SortStableFunc(out, func(a, b machine.ScriptRun) int { return a.Start.Compare(b.Start) })
	return out
}
