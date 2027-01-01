package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"time"

	"AtlHyper/atlhyper_master/api/gateway/handler/account"
	"AtlHyper/tools/bigcluster/world"
)

// page 一个页面接口
type page struct{ name, path string }

func pagesOf(w *world.World) []page {
	detail := w.ServiceNames(1)[0]
	return []page{
		{"总览简报", "/api/v2/overview/brief?tz=UTC"},
		{"总览的事件数", "/api/v2/aiops/incidents/stats"},
		{"事件列表", "/api/v2/aiops/incidents?limit=20&grouped=true"},
		{"事件概况", "/api/v2/aiops/incidents/overview?tz=UTC"},
		{"Pod 列表", "/api/v2/pods"},
		{"Pod 列表（limit=50）", "/api/v2/pods?limit=50"},
		{"Deployment 列表", "/api/v2/deployments"},
		{"ConfigMap 列表", "/api/v2/configmaps"},
		{"K8s 事件列表", "/api/v2/events"},
		{"基础设施：节点与机器", "/api/v2/observe/machines"},
		{"基础设施：汇总", "/api/v2/observe/metrics/summary"},
		{"服务清单", "/api/v2/observe/services"},
		{"服务地图", "/api/v2/observe/services/map"},
		{"服务详情", "/api/v2/observe/services/" + detail.Namespace + "/" + detail.Name},
		{"搜索", "/api/v2/search?q=checkout"},
	}
}

// pageResult 一个接口要了几次：中位数与最久、回多大
type pageResult struct {
	page
	Status      int
	Median, Max time.Duration
	Bytes       int
}

// pageClient 以管理员身份读页面接口
type pageClient struct {
	base, cluster, token string
	http                 http.Client
}

func login(base, cluster, user, password string) (*pageClient, error) {
	body, _ := json.Marshal(map[string]string{"username": user, "password": password})
	resp, err := http.Post(base+"/api/v2/user/login", "application/json", bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	var out account.SessionResponse
	raw, _ := io.ReadAll(resp.Body)
	if err := json.Unmarshal(raw, &out); err != nil || resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("登录主控：状态 %d", resp.StatusCode)
	}
	return &pageClient{base: base, cluster: cluster, token: out.Data.AccessToken, http: http.Client{Timeout: 60 * time.Second}}, nil
}

func (c *pageClient) measure(p page, times int) (pageResult, error) {
	out := pageResult{page: p}
	u, err := url.Parse(c.base + p.path)
	if err != nil {
		return out, err
	}
	q := u.Query()
	q.Set("cluster_id", c.cluster)
	u.RawQuery = q.Encode()
	var took []time.Duration
	for range times {
		req, _ := http.NewRequest(http.MethodGet, u.String(), nil)
		req.Header.Set("Authorization", "Bearer "+c.token)
		started := time.Now()
		resp, err := c.http.Do(req)
		if err != nil {
			return out, err
		}
		n, _ := io.Copy(io.Discard, resp.Body)
		resp.Body.Close()
		took = append(took, time.Since(started))
		out.Status, out.Bytes = resp.StatusCode, int(n)
	}
	slices.Sort(took)
	out.Median, out.Max = took[len(took)/2], took[len(took)-1]
	return out, nil
}
