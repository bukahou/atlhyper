package tools

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"

	corev1 "k8s.io/api/core/v1"

	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/model_v3/cluster"
)

// query_cluster describe Pod 交给模型的要点。Agent 读到的是 API Server 的原始 Pod 对象，字段名（restartCount 等）
// 会被模型原样抄进正文；这里整理成能直接写进正文的几行：状态、各容器重启几次、上次为什么被终止、资源申请与上限。
// 要原始对象时用 get

// podBrief 一个 Pod 的要点
type podBrief struct {
	Namespace, Name string
	Node            string
	Phase           string               // Running / Pending / Succeeded / Failed / Unknown
	Reason          string               // Pod 自己的原因（如 Evicted）
	Ready, Total    int                  // 就绪的业务容器 / 业务容器总数
	Created         time.Time            // metadata.creationTimestamp：这个实例的创建时刻（重建过的 Pod 重启次数从 0 算）
	Deletion        *cluster.PodDeletion // 正在被删除时才有
	Containers      []containerBrief
}

// containerBrief 一个容器的要点
type containerBrief struct {
	Name      string
	Init      bool
	Ready     bool
	State     string    // 运行中 / 等待中 / 已终止 / 还没有状态
	Reason    string    // 等待或终止的原因（CrashLoopBackOff、OOMKilled 等 K8s 的原值）
	Since     time.Time // 运行中：从什么时候起
	Restarts  int32
	Last      *lastTermination
	Resources map[string][2]string // cpu / memory → 申请、上限（K8s 的写法，没写为空串）
}

// lastTermination 上一次被终止
type lastTermination struct {
	Reason   string
	ExitCode int32
	At       time.Time
}

// describePod Agent 给的原始 Pod JSON → 要点；解析不了时报错（⛔ 不把半截结果当成要点）
func describePod(raw string) (string, error) {
	var pod corev1.Pod
	if err := json.Unmarshal([]byte(raw), &pod); err != nil {
		return "", fmt.Errorf("解析 Pod 对象失败: %w", err)
	}
	if pod.Name == "" {
		return "", fmt.Errorf("Station 给的不是 Pod 对象")
	}
	return briefOfPod(&pod).text(), nil
}

func briefOfPod(pod *corev1.Pod) podBrief {
	b := podBrief{Namespace: pod.Namespace, Name: pod.Name, Node: pod.Spec.NodeName, Phase: string(pod.Status.Phase), Reason: pod.Status.Reason, Created: pod.CreationTimestamp.Time}
	if pod.DeletionTimestamp != nil {
		d := cluster.PodDeletionOf(pod.DeletionTimestamp.Time, pod.DeletionGracePeriodSeconds)
		b.Deletion = &d
	}
	add := func(specs []corev1.Container, statuses []corev1.ContainerStatus, init bool) {
		byName := make(map[string]corev1.ContainerStatus, len(statuses))
		for _, st := range statuses {
			byName[st.Name] = st
		}
		for _, c := range specs {
			cb := containerBrief{Name: c.Name, Init: init, State: "还没有状态", Resources: map[string][2]string{}}
			for _, r := range []corev1.ResourceName{corev1.ResourceCPU, corev1.ResourceMemory} {
				var pair [2]string
				if q, ok := c.Resources.Requests[r]; ok {
					pair[0] = q.String()
				}
				if q, ok := c.Resources.Limits[r]; ok {
					pair[1] = q.String()
				}
				cb.Resources[string(r)] = pair
			}
			if st, ok := byName[c.Name]; ok {
				cb.Ready, cb.Restarts = st.Ready, st.RestartCount
				switch s := st.State; {
				case s.Running != nil:
					cb.State, cb.Since = "运行中", s.Running.StartedAt.Time
				case s.Waiting != nil:
					cb.State, cb.Reason = "等待中", s.Waiting.Reason
				case s.Terminated != nil:
					cb.State, cb.Reason = "已终止", s.Terminated.Reason
				}
				if t := st.LastTerminationState.Terminated; t != nil {
					cb.Last = &lastTermination{Reason: t.Reason, ExitCode: t.ExitCode, At: t.FinishedAt.Time}
				}
			}
			if !init {
				b.Total++
				if cb.Ready {
					b.Ready++
				}
			}
			b.Containers = append(b.Containers, cb)
		}
	}
	add(pod.Spec.InitContainers, pod.Status.InitContainerStatuses, true)
	add(pod.Spec.Containers, pod.Status.ContainerStatuses, false)
	return b
}

// text 写成几行：第一行 Pod 与节点，第二行阶段与就绪，正在被删除时接一行，之后每个容器一行；
// 有容器重启 0 次、没有上一次被终止的记录时最后接一行 Pod 的创建时刻（工具不知道要看哪一段，写明早于创建时刻的那段看不到）
func (b podBrief) text() string {
	var out strings.Builder
	fmt.Fprintf(&out, "Pod %s/%s", b.Namespace, b.Name)
	if b.Node != "" {
		fmt.Fprintf(&out, "（节点 %s）", b.Node)
	}
	fmt.Fprintf(&out, "\n阶段：%s", orUnset(b.Phase, "未知"))
	if b.Reason != "" {
		fmt.Fprintf(&out, "（%s）", b.Reason)
	}
	fmt.Fprintf(&out, "；就绪 %d/%d\n", b.Ready, b.Total)
	if b.Deletion != nil {
		out.WriteString(aiops.DescribePodDeletion(*b.Deletion) + "\n")
	}
	noRecord := false
	for _, c := range b.Containers {
		label := "容器"
		if c.Init {
			label = "初始化容器"
		}
		parts := []string{c.stateText()}
		if !c.Init {
			parts = append(parts, map[bool]string{true: "就绪", false: "没就绪"}[c.Ready])
		}
		parts = append(parts, fmt.Sprintf("重启 %d 次", c.Restarts))
		switch l := c.Last; {
		case l != nil:
			parts = append(parts, fmt.Sprintf("上次被终止：%s（退出码 %d，%s）", orUnset(l.Reason, "原因不明"), l.ExitCode, stamp(l.At)))
		case c.Restarts == 0:
			parts = append(parts, aiops.NoTerminationRecord)
			noRecord = true
		default:
			parts = append(parts, "重启过，但没有上一次被终止的记录")
		}
		for _, r := range []struct{ key, name string }{{"cpu", "CPU"}, {"memory", "内存"}} {
			pair := c.Resources[r.key]
			parts = append(parts, fmt.Sprintf("%s 申请 %s、上限 %s", r.name, orUnset(pair[0], "没写"), orUnset(pair[1], "没写")))
		}
		fmt.Fprintf(&out, "%s %s：%s\n", label, c.Name, strings.Join(parts, "；"))
	}
	if noRecord {
		out.WriteString(aiops.DescribePodInstance(b.Created, time.Time{}, "") + "\n")
	}
	return strings.TrimRight(out.String(), "\n")
}

func (c containerBrief) stateText() string {
	switch {
	case c.State == "运行中" && !c.Since.IsZero():
		return fmt.Sprintf("运行中（%s 起）", stamp(c.Since))
	case c.Reason != "":
		return fmt.Sprintf("%s（%s）", c.State, c.Reason)
	}
	return c.State
}

func stamp(t time.Time) string {
	if t.IsZero() {
		return "时间不明"
	}
	return t.UTC().Format(time.RFC3339)
}

func orUnset(v, unset string) string {
	if v == "" {
		return unset
	}
	return v
}
