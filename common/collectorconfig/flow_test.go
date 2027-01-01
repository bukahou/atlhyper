package collectorconfig

import (
	"maps"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// 指标在管道里走一遍。测试里起不了采集器，下面的各个处理照它的源码（contrib v0.151.0）写：
//   - filter：对得上任何一条的丢掉（processor/filterprocessor）
//   - transform：一条一条做；出现这里不认识的写法时测试失败，要先照 pkg/ottl 补上
//   - groupbyattrs：把数据点上的几个属性挪到资源上（processor/groupbyattrsprocessor/processor.go）
//   - resource：upsert 盖掉，insert 只在没有时写（internal/coreinternal/attraction）
//   - k8sattributes：按配置里的先后认 Pod，补上它的属性，已经有的不盖（processor/k8sattributesprocessor）

// flowPoint 一个数据点：指标名、资源属性、自己的属性
type flowPoint struct {
	name            string
	resource, attrs map[string]string
	noValue         bool   // FLAG_NO_RECORDED_VALUE
	connection      string // 连过来的是哪个 Pod；空 = 地址对不上任何 Pod（宿主机网络的）
}

// runPipeline 一批数据点从头到尾走一条管道，得到送出去的
func runPipeline(t *testing.T, c config, pipelineID string, points []flowPoint) []flowPoint {
	t.Helper()
	return runPipelineFrom(t, c, pipelineID, nil, points)
}

// runPipelineFrom 同 runPipeline；headers 是送来这一批的那次请求的头
func runPipelineFrom(t *testing.T, c config, pipelineID string, headers map[string]string, points []flowPoint) []flowPoint {
	t.Helper()
	pl, ok := c.Service.Pipelines[pipelineID]
	if !ok {
		t.Fatalf("没有管道 %s", pipelineID)
	}
	out := make([]flowPoint, len(points))
	for i, p := range points {
		out[i] = flowPoint{name: p.name, noValue: p.noValue, connection: p.connection, resource: cloned(p.resource), attrs: cloned(p.attrs)}
	}
	for _, id := range pl.Processors {
		switch p := c.Processors[id].(type) {
		case metricFilter:
			out = slices.DeleteFunc(out, func(point flowPoint) bool { return dropped(t, p, point) })
		case transform:
			for i := range out {
				out[i] = transformed(t, p, out[i])
			}
		case groupByAttributes:
			for i := range out {
				for _, key := range p.Keys {
					if value, ok := out[i].attrs[key]; ok {
						out[i].resource[key] = value
						delete(out[i].attrs, key)
					}
				}
			}
		case resourceProcessor:
			for i := range out {
				applyResource(withHeaders(p, headers), out[i].resource)
			}
		case k8sAttributes:
			for i := range out {
				attachPod(p, out[i].resource, out[i].connection)
			}
		case unwritableFilter: // 这里的数据点都有类型、都是刚采的，只剩没有读数的
			out = slices.DeleteFunc(out, func(point flowPoint) bool { return point.noValue })
		case memoryLimiter: // 不改数据
		default:
			t.Fatalf("不认识的处理 %s（%T），这里的模拟要跟着改", id, p)
		}
	}
	return out
}

// withHeaders 把从请求头里取的换成取到的值；头里没有的那一条什么也不做
func withHeaders(p resourceProcessor, headers map[string]string) resourceProcessor {
	var out resourceProcessor
	for _, a := range p.Attributes {
		if a.FromContext != "" {
			value, ok := headers[strings.TrimPrefix(a.FromContext, "metadata.")]
			if !ok {
				continue
			}
			a.Value = value
		}
		out.Attributes = append(out.Attributes, a)
	}
	return out
}

// cloned 复制一份能改的；nil 也给一个空的
func cloned(m map[string]string) map[string]string {
	out := map[string]string{}
	maps.Copy(out, m)
	return out
}

// clusterPods 集群里有的 Pod：认得出来时补上的属性。宿主机网络的不按地址登记
var clusterPods = []map[string]string{
	{"k8s.pod.name": "checkout-0", "k8s.pod.uid": "00000000-0000-0000-0000-0000000000c0", "k8s.namespace.name": "shop", "k8s.node.name": "node-1",
		"k8s.statefulset.name": "checkout", "k8s.pod.start_time": "2026-12-01T00:00:00Z"},
	{"k8s.pod.name": "agent-x7k2p", "k8s.pod.uid": "00000000-0000-0000-0000-000000000001", "k8s.namespace.name": "observability", "k8s.node.name": "node-1",
		"k8s.daemonset.name": "agent", "k8s.pod.start_time": "2026-12-01T00:00:00Z"},
}

// attachPod 第一条各项都有值的规则说了算：按它找不到 Pod 时不再试下一条。
// 连接的来源地址一直有；connection 是它对上的 Pod，空的是机器的地址，对不上
func attachPod(p k8sAttributes, resource map[string]string, connection string) {
	byConnection := false
	var identifiers []string
	for _, association := range p.PodAssociation {
		identifiers = nil
		for _, source := range association.Sources {
			if source.From == "connection" {
				byConnection = true
				break
			}
			if resource[source.Name] == "" {
				identifiers = nil
				break
			}
			identifiers = append(identifiers, source.Name)
		}
		if identifiers != nil || byConnection {
			break
		}
	}
	for _, pod := range clusterPods {
		if byConnection && (connection == "" || pod["k8s.pod.name"] != connection) {
			continue
		}
		if !byConnection && (len(identifiers) == 0 || slices.ContainsFunc(identifiers, func(key string) bool { return pod[key] != resource[key] })) {
			continue
		}
		for key, value := range pod {
			if slices.Contains(p.Extract.Metadata, key) && resource[key] == "" {
				resource[key] = value
			}
		}
		for _, label := range p.Extract.Labels {
			if value := pod["label "+label.Key]; value != "" && resource[label.TagName] == "" {
				resource[label.TagName] = value
			}
		}
		if resource["k8s.container.name"] != "" || pod["containers"] == "1" { // 只有一个容器的 Pod 不用说是哪个容器
			if resource[attributeImageTag] == "" {
				resource[attributeImageTag] = "1.2.3"
			}
			if image := pod["image"]; image != "" && resource[attributeImageName] == "" {
				resource[attributeImageName] = image
			}
		}
		return
	}
}

var (
	onlyNamed   = regexp.MustCompile(`^not IsMatch\(metric\.name, ("(?:\\.|[^"\\])*")\)$`)
	deleteKeys  = regexp.MustCompile(`^delete_matching_keys\(attributes, ("(?:\\.|[^"\\])*")\)$`)
	notNamed    = regexp.MustCompile(`metric\.name != "([^"]+)"`)
	copyAttr    = regexp.MustCompile(`^set\(attributes\["([^"]+)"\], attributes\["([^"]+)"\]\)$`)
	deleteAttr  = regexp.MustCompile(`^delete_key\(attributes, "([^"]+)"\)$`)
	rename      = regexp.MustCompile(`^set\(name, "([^"]+)"\) +where name == "([^"]+)"$`)
	keepKeys    = regexp.MustCompile(`^keep_keys\(attributes, \[([^\]]*)\]\)(?: where attributes\["([^"]+)"\] == "([^"]+)")?$`)
	setFrom     = regexp.MustCompile(`^set\(attributes\["([^"]+)"\], resource\.attributes\["([^"]+)"\]\) where resource\.attributes\["([^"]+)"\] != nil$`)
	setWhere    = regexp.MustCompile(`^set\(attributes\["([^"]+)"\], attributes\["([^"]+)"\]\) where attributes\["([^"]+)"\] (==|!=) (nil|"[^"]*")$`)
	extractTo   = regexp.MustCompile(`^set\(attributes\["([^"]+)"\], ExtractPatterns\(attributes\["([^"]+)"\], ("(?:\\.|[^"\\])*")\)\["([^"]+)"\]\)$`)
	scales      = regexp.MustCompile(`^scale_metric\([0-9.]+, "[^"]+"\) where name == "[^"]+"$`) // 只改数值
	truncateAll = regexp.MustCompile(`^truncate_all\(attributes, ([0-9]+)\)$`)
	limitKeys   = regexp.MustCompile(`^limit\(attributes, ([0-9]+), \[\]\)$`)
	onlyFor     = regexp.MustCompile(` where attributes\["([^"]+)"\] != nil$`)
)

func dropped(t *testing.T, f metricFilter, p flowPoint) bool {
	t.Helper()
	for _, condition := range f.Conditions {
		if names := notNamed.FindAllStringSubmatch(condition, -1); names != nil {
			if !slices.ContainsFunc(names, func(m []string) bool { return m[1] == p.name }) {
				return true
			}
		} else if m := onlyNamed.FindStringSubmatch(condition); m != nil {
			if !regexp.MustCompile(ottlString(t, m[1])).MatchString(p.name) {
				return true
			}
		} else if strings.HasPrefix(condition, "datapoint.time > ") { // 这里的都是刚采的
		} else if condition != "datapoint.flags == FLAG_NO_RECORDED_VALUE" {
			t.Fatalf("不认识的条件，这里的模拟要跟着改：%s", condition)
		} else if p.noValue {
			return true
		}
	}
	return false
}

func transformed(t *testing.T, tr transform, p flowPoint) flowPoint {
	t.Helper()
	return transformedBy(t, tr.Metrics, p)
}

func transformedBy(t *testing.T, groups []statementsGroup, p flowPoint) flowPoint {
	t.Helper()
	for _, group := range groups {
		attrs := p.attrs
		if group.Context == "resource" {
			attrs = p.resource
		}
		for _, statement := range group.Statements {
			if group.Context == "resource" && resourceStatement(t, statement, attrs) {
			} else if m := copyAttr.FindStringSubmatch(statement); m != nil {
				if value, ok := attrs[m[2]]; ok {
					attrs[m[1]] = value
				}
			} else if m := setFrom.FindStringSubmatch(statement); m != nil && group.Context == "datapoint" {
				if value, ok := p.resource[m[2]]; ok && p.resource[m[3]] != "" {
					attrs[m[1]] = value
				}
			} else if m := setWhere.FindStringSubmatch(statement); m != nil {
				have, ok := attrs[m[3]]
				matches := ok && have == strings.Trim(m[5], `"`)
				if m[5] == "nil" {
					matches = !ok
				}
				if value, exists := attrs[m[2]]; exists && matches == (m[4] == "==") {
					attrs[m[1]] = value
				}
			} else if m := extractTo.FindStringSubmatch(statement); m != nil {
				pattern := regexp.MustCompile(ottlString(t, m[3]))
				if found := pattern.FindStringSubmatch(attrs[m[2]]); found != nil {
					attrs[m[1]] = found[pattern.SubexpIndex(m[4])]
				}
			} else if scales.MatchString(statement) && group.Context == "metric" {
			} else if m := deleteKeys.FindStringSubmatch(statement); m != nil {
				pattern := regexp.MustCompile(ottlString(t, m[1]))
				maps.DeleteFunc(attrs, func(key, _ string) bool { return pattern.MatchString(key) })
			} else if m := deleteAttr.FindStringSubmatch(statement); m != nil {
				delete(attrs, m[1])
			} else if m := truncateAll.FindStringSubmatch(statement); m != nil {
				longest, _ := strconv.Atoi(m[1])
				for key, value := range attrs {
					attrs[key] = value[:min(len(value), longest)]
				}
			} else if m := limitKeys.FindStringSubmatch(statement); m != nil {
				most, _ := strconv.Atoi(m[1])
				for i, key := range slices.Sorted(maps.Keys(attrs)) {
					if i >= most {
						delete(attrs, key)
					}
				}
			} else if m := rename.FindStringSubmatch(statement); m != nil && group.Context == "metric" {
				if p.name == m[2] {
					p.name = m[1]
				}
			} else if m := keepKeys.FindStringSubmatch(statement); m != nil {
				if m[2] == "" || attrs[m[2]] == m[3] {
					maps.DeleteFunc(attrs, func(key, _ string) bool { return !strings.Contains(m[1], `"`+key+`"`) })
				}
			} else if m := onlyFor.FindStringSubmatch(statement); m != nil && attrs[m[1]] == "" { // 只对有这个属性的起作用
			} else {
				t.Fatalf("不认识的语句，这里的模拟要跟着改（%s）：%s", group.Context, statement)
			}
		}
	}
	return p
}
