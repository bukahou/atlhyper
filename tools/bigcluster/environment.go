package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	agentconfig "AtlHyper/atlhyper_agent_v2/config"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/tools/bigcluster/world"
)

const (
	// checkWithin 最多等多久：Agent 起来、认完环境、第一份带着它的快照推到
	checkWithin = 90 * time.Second
	checkEvery  = 2 * time.Second
)

// runEnvironment 造一种环境，等主控收到它是什么样，把环境体检原样打出来（JSON）
func runEnvironment(args []string) error {
	o := options{size: world.Size{Nodes: 1, PodsPerNode: 80}, interval: 5 * time.Second, agent: limits{goMB: 1000}, controller: limits{goMB: 1000},
		agentEnv: []string{"POD_NAMESPACE=" + world.OwnNamespace, "AGENT_CONTAINER_LOG_NAMESPACES=" + agentconfig.NoLogNamespaces, "OTEL_EXPORTER_OTLP_ENDPOINT=http://127.0.0.1:9", "STATION_SCRAPE_CILIUM_ENVOY=true", "STATION_SCRAPE_CILIUM_DROPS=false"}}
	f := flag.NewFlagSet("environment", flag.ContinueOnError)
	name := f.String("flavor", "", "哪一种："+strings.Join(world.FlavorNames(), "、"))
	f.IntVar(&o.size.Nodes, "nodes", o.size.Nodes, "节点数")
	f.IntVar(&o.traced, "traced", 0, "几个服务在报链路（0 = 应用什么都没接）")
	if err := f.Parse(args); err != nil {
		return err
	}
	var ok bool
	if o.flavor, ok = world.FlavorOf(*name); !ok {
		return fmt.Errorf("没有 %q 这一种；有 %s", *name, strings.Join(world.FlavorNames(), "、"))
	}
	var err error
	if o.outDir, err = os.MkdirTemp("", "bigcluster-"); err != nil {
		return err
	}
	defer os.RemoveAll(o.outDir)
	r := &runner{options: o}
	defer r.stop()
	if err := r.start(); err != nil {
		return err
	}
	raw, err := r.environmentCheck()
	if err != nil {
		return err
	}
	fmt.Println(string(raw))
	return nil
}

// environmentCheck 等到主控判得出版本（Agent 认完了环境）为止
func (r *runner) environmentCheck() ([]byte, error) {
	address := r.masterWeb + "/api/v2/environment?cluster_id=" + url.QueryEscape(clusterID)
	last := "还没有回应"
	for deadline := time.Now().Add(checkWithin); time.Now().Before(deadline); time.Sleep(checkEvery) {
		for _, c := range []*child{r.agentProc, r.master} {
			if err := c.exited(); err != nil {
				return nil, err
			}
		}
		resp, err := http.Get(address)
		if err != nil {
			last = err.Error()
			continue
		}
		raw, err := io.ReadAll(resp.Body)
		resp.Body.Close()
		if err != nil || resp.StatusCode != http.StatusOK {
			last = fmt.Sprintf("状态 %d", resp.StatusCode)
			continue
		}
		var check model.EnvironmentCheck
		if err := json.Unmarshal(raw, &check); err != nil {
			return nil, err
		}
		if recognised(&check) {
			return raw, nil
		}
		last = "Agent 还没认完环境"
	}
	return nil, fmt.Errorf("等了 %s 还没有体检的结果：%s", checkWithin, last)
}

// recognised Station 带来过环境了：没带来之前体检说它是旧版
func recognised(check *model.EnvironmentCheck) bool {
	if check.CheckedAt == nil {
		return false
	}
	for _, it := range check.Attention {
		if it.Key == model.EnvironmentStation {
			return false
		}
	}
	return true
}
