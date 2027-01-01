// summary_columns_workload.go Pod 与各种工作负载的列。

package command

import "fmt"

func podColumns() []column {
	return []column{
		{"NAME", extractName},
		{"NAMESPACE", extractNamespace},
		{"STATUS", func(m map[string]interface{}) string {
			return getPodStatus(m)
		}},
		{"RESTARTS", func(m map[string]interface{}) string {
			return getPodRestarts(m)
		}},
		{"AGE", extractAge},
		// 最近一次退出：给 AI 的重启原因证据（只有次数时模型会编造原因）
		{"LAST-EXIT", func(m map[string]interface{}) string {
			return getPodLastExit(m)
		}},
	}
}

func deploymentColumns() []column {
	return []column{
		{"NAME", extractName},
		{"NAMESPACE", extractNamespace},
		{"READY", func(m map[string]interface{}) string {
			ready := nestedInt(m, "status", "readyReplicas")
			total := nestedInt(m, "spec", "replicas")
			return fmt.Sprintf("%d/%d", ready, total)
		}},
		{"UP-TO-DATE", func(m map[string]interface{}) string {
			return fmt.Sprintf("%d", nestedInt(m, "status", "updatedReplicas"))
		}},
		{"AVAILABLE", func(m map[string]interface{}) string {
			return fmt.Sprintf("%d", nestedInt(m, "status", "availableReplicas"))
		}},
		{"AGE", extractAge},
	}
}

func statefulSetColumns() []column {
	return []column{
		{"NAME", extractName},
		{"NAMESPACE", extractNamespace},
		{"READY", func(m map[string]interface{}) string {
			ready := nestedInt(m, "status", "readyReplicas")
			total := nestedInt(m, "spec", "replicas")
			return fmt.Sprintf("%d/%d", ready, total)
		}},
		{"AGE", extractAge},
	}
}

func daemonSetColumns() []column {
	return []column{
		{"NAME", extractName},
		{"NAMESPACE", extractNamespace},
		{"DESIRED", func(m map[string]interface{}) string {
			return fmt.Sprintf("%d", nestedInt(m, "status", "desiredNumberScheduled"))
		}},
		{"CURRENT", func(m map[string]interface{}) string {
			return fmt.Sprintf("%d", nestedInt(m, "status", "currentNumberScheduled"))
		}},
		{"READY", func(m map[string]interface{}) string {
			return fmt.Sprintf("%d", nestedInt(m, "status", "numberReady"))
		}},
		{"AGE", extractAge},
	}
}

func jobColumns() []column {
	return []column{
		{"NAME", extractName},
		{"NAMESPACE", extractNamespace},
		{"COMPLETIONS", func(m map[string]interface{}) string {
			succeeded := nestedInt(m, "status", "succeeded")
			total := nestedInt(m, "spec", "completions")
			return fmt.Sprintf("%d/%d", succeeded, total)
		}},
		{"AGE", extractAge},
	}
}

func cronJobColumns() []column {
	return []column{
		{"NAME", extractName},
		{"NAMESPACE", extractNamespace},
		{"SCHEDULE", func(m map[string]interface{}) string {
			return nestedStr(m, "spec", "schedule")
		}},
		{"SUSPEND", func(m map[string]interface{}) string {
			if nestedBool(m, "spec", "suspend") {
				return "True"
			}
			return "False"
		}},
		{"AGE", extractAge},
	}
}

func replicaSetColumns() []column {
	return []column{
		{"NAME", extractName},
		{"NAMESPACE", extractNamespace},
		{"DESIRED", func(m map[string]interface{}) string {
			return fmt.Sprintf("%d", nestedInt(m, "spec", "replicas"))
		}},
		{"CURRENT", func(m map[string]interface{}) string {
			return fmt.Sprintf("%d", nestedInt(m, "status", "replicas"))
		}},
		{"READY", func(m map[string]interface{}) string {
			return fmt.Sprintf("%d", nestedInt(m, "status", "readyReplicas"))
		}},
		{"AGE", extractAge},
	}
}

func hpaColumns() []column {
	return []column{
		{"NAME", extractName},
		{"NAMESPACE", extractNamespace},
		{"REFERENCE", func(m map[string]interface{}) string {
			kind := nestedStr(m, "spec", "scaleTargetRef", "kind")
			name := nestedStr(m, "spec", "scaleTargetRef", "name")
			return fmt.Sprintf("%s/%s", kind, name)
		}},
		{"MINPODS", func(m map[string]interface{}) string {
			return fmt.Sprintf("%d", nestedInt(m, "spec", "minReplicas"))
		}},
		{"MAXPODS", func(m map[string]interface{}) string {
			return fmt.Sprintf("%d", nestedInt(m, "spec", "maxReplicas"))
		}},
		{"REPLICAS", func(m map[string]interface{}) string {
			return fmt.Sprintf("%d", nestedInt(m, "status", "currentReplicas"))
		}},
		{"AGE", extractAge},
	}
}
