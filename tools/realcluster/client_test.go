//go:build realcluster

package realcluster

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os/exec"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/shared/model"
)

// tracedServices 服务清单里有链路数据的几个：接口按应用分块给（view.Items 只在主控里用，接口里没有）
func tracedServices(view model.ServiceListView) (rows []model.ServiceRow) {
	for _, app := range view.Apps {
		rows = append(rows, app.Services...)
	}
	return rows
}

const (
	pollEvery = 10 * time.Second
	perSecond = 10 // 每个域名每秒发几个
)

// client 以管理员身份读主控的接口；shop 是发请求的那个 Pod
type client struct {
	http                 *http.Client
	master, load         string
	cluster              string
	user, password, auth string
	authUntil            time.Time
	sentAt               time.Time // 请求全部发完的时刻
}

func connect(t *testing.T, cluster string) *client {
	t.Helper()
	address := func(namespace, service string) string {
		return "http://" + kubectl(t, "get", "service", "--namespace", namespace, service, "--output", "jsonpath={.spec.clusterIP}") + ":8080"
	}
	secret := func(key string) string {
		raw, err := base64.StdEncoding.DecodeString(kubectl(t, "get", "secret", "--namespace", "atlhyper", "atlhyper-secrets", "--output", "jsonpath={.data."+key+"}"))
		if err != nil || len(raw) == 0 {
			t.Fatalf("Secret 里没有 %s", key) // ⛔ 不打印内容
		}
		return string(raw)
	}
	c := &client{http: &http.Client{Timeout: 5 * time.Minute}, master: address("atlhyper", "atlhyper-controller"),
		cluster: cluster, user: "admin", password: secret("MASTER_ADMIN_PASSWORD")}
	if _, outside := outsidePart(); !outside {
		c.load = address("shop", "load")
	}
	eventually(t, 3*time.Minute, c.signIn)
	return c
}

func (c *client) signIn() error {
	var session struct {
		Data struct {
			AccessToken string `json:"accessToken"`
			ExpiresIn   int    `json:"expiresIn"`
		} `json:"data"`
	}
	c.auth = ""
	c.authUntil = time.Now().Add(time.Hour) // 登录这一次不再登录
	if err := c.post("/api/v2/user/login", map[string]string{"username": c.user, "password": c.password}, &session); err != nil {
		c.authUntil = time.Time{}
		return err
	}
	c.auth, c.authUntil = session.Data.AccessToken, time.Now().Add(time.Duration(session.Data.ExpiresIn)*time.Second/2)
	return nil
}

func (c *client) get(path string, out any, params ...string) error {
	query := url.Values{"cluster_id": {c.cluster}}
	for i := 0; i+1 < len(params); i += 2 {
		query.Set(params[i], params[i+1])
	}
	return c.call(http.MethodGet, path+"?"+query.Encode(), nil, out)
}

func (c *client) post(path string, in, out any) error {
	body, err := json.Marshal(in)
	if err != nil {
		return err
	}
	return c.call(http.MethodPost, path, body, out)
}

func (c *client) call(method, path string, body []byte, out any) error {
	if time.Now().After(c.authUntil) {
		if err := c.signIn(); err != nil {
			return err
		}
	}
	req, err := http.NewRequest(method, c.master+path, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	if c.auth != "" {
		req.Header.Set("Authorization", "Bearer "+c.auth)
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		return err
	}
	if resp.StatusCode >= http.StatusMultipleChoices {
		return fmt.Errorf("%s %s 回了 %d：%.300s", method, path, resp.StatusCode, raw)
	}
	if out == nil {
		return nil
	}
	return json.Unmarshal(raw, out)
}

// send 让集群里的那个 Pod 发请求，发完才回：各种状态码各几个
func (c *client) send(t *testing.T, target string, count, slow, fail int) map[string]int {
	t.Helper()
	statuses, err := c.trySend(target, count, slow, fail)
	if statuses == nil {
		t.Fatal(err)
	}
	if err != nil {
		t.Logf("%s：%v", target, err)
	}
	return statuses
}

// trySend 发完才回。statuses 是各种回应各几个；有几个没有收到回应时 err 说最后一次是为什么
func (c *client) trySend(target string, count, slow, fail int) (statuses map[string]int, err error) {
	form := url.Values{"url": {target}, "perSecond": {strconv.Itoa(perSecond)}, "count": {strconv.Itoa(count)}, "slow": {strconv.Itoa(slow)}, "fail": {strconv.Itoa(fail)}}
	resp, err := c.http.PostForm(c.load+"/send", form)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	var out struct {
		Statuses map[string]int `json:"statuses"`
		Error    string         `json:"error"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return nil, err
	}
	if out.Error != "" {
		err = errors.New(out.Error)
	}
	return out.Statuses, err
}

// sendUntilClosed 一直发失败的请求，发完或测试结束（连接断开）为止；不看结果
func (c *client) sendUntilClosed(target string, count int) {
	form := url.Values{"url": {target}, "perSecond": {strconv.Itoa(perSecond)}, "count": {strconv.Itoa(count)}, "fail": {strconv.Itoa(count)}}
	if resp, err := (&http.Client{}).PostForm(c.load+"/send", form); err == nil {
		resp.Body.Close()
	}
}

type incident struct {
	ID        string       `json:"id"`
	Subject   string       `json:"subject"`
	Name      string       `json:"subjectName"`
	Namespace string       `json:"subjectNamespace"`
	State     string       `json:"state"`
	Severity  string       `json:"severity"`
	What      model.Phrase `json:"what"`
}

// on 事件是不是在这个应用上：它的服务、入口、工作负载、Pod，或它的域名
func (i incident) on(app string) bool {
	return i.Namespace == "shop" && (i.Name == app || strings.HasPrefix(i.Name, app+"-")) || strings.Contains(i.Name, app+".shop.test")
}

func (c *client) incidents(t *testing.T) []incident {
	t.Helper()
	var list struct {
		Data []incident `json:"data"`
	}
	if err := c.get("/api/v2/aiops/incidents", &list, "limit", "100"); err != nil {
		t.Fatal(err)
	}
	return list.Data
}

// checkup 环境体检的一份结果
type checkup struct{ model.EnvironmentCheck }

func (c *client) environment(t *testing.T) checkup {
	t.Helper()
	var out checkup
	if err := c.get("/api/v2/environment", &out.EnvironmentCheck); err != nil {
		t.Log(err)
	}
	return out
}

func (c checkup) fine(key string) (model.EnvironmentRow, error) {
	return c.row(c.Fine, "都正常", key)
}

// absent 本来就没有的一样
func (c checkup) absent(key string) (model.EnvironmentRow, error) {
	return c.row(c.Absent, "本来就没有", key)
}

func (c checkup) row(rows []model.EnvironmentRow, block, key string) (model.EnvironmentRow, error) {
	if i := slices.IndexFunc(rows, func(r model.EnvironmentRow) bool { return r.Key == key }); i >= 0 {
		return rows[i], nil
	}
	return model.EnvironmentRow{}, fmt.Errorf("「%s」里没有 %s：\n%s", block, key, c)
}

// item 要做的、要留意的里面的一样
func (c checkup) item(key string) (model.EnvironmentItem, error) {
	all := slices.Concat(c.Todo, c.Attention)
	if i := slices.IndexFunc(all, func(it model.EnvironmentItem) bool { return it.Key == key }); i >= 0 {
		return all[i], nil
	}
	return model.EnvironmentItem{}, fmt.Errorf("要做的、要留意的里没有 %s：\n%s", key, c)
}

func (c checkup) String() string {
	var b strings.Builder
	line := func(class, key string, said ...model.Phrase) {
		fmt.Fprintf(&b, "[%s] %s", class, key)
		for _, p := range said {
			fmt.Fprintf(&b, " %s %v", p.Code, p.Params)
		}
		b.WriteByte('\n')
	}
	line("最上面", "", c.Summary)
	line("认出", "", c.Tags...)
	for class, items := range map[string][]model.EnvironmentItem{"要做的": c.Todo, "要留意的": c.Attention} {
		for _, it := range items {
			line(class, it.Key, it.Tag, it.Why)
		}
	}
	for class, rows := range map[string][]model.EnvironmentRow{"都正常": c.Fine, "本来就没有": c.Absent, "说不出来": c.Unknown} {
		for _, r := range rows {
			line(class, r.Key, r.Text)
		}
	}
	return b.String()
}

// eventually 隔一会儿看一次，到时间还不对才算失败
func eventually(t *testing.T, limit time.Duration, check func() error) {
	t.Helper()
	started := time.Now()
	for {
		err := check()
		if err == nil {
			t.Logf("等了 %s", time.Since(started).Round(time.Second))
			return
		}
		if time.Since(started) > limit {
			t.Fatalf("等了 %s 还是不对：%v", limit, err)
		}
		time.Sleep(pollEvery)
	}
}

func kubectl(t *testing.T, args ...string) string {
	t.Helper()
	var stderr bytes.Buffer
	cmd := exec.Command("kubectl", args...)
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("kubectl %s：%v %s", strings.Join(args, " "), err, stderr.String())
	}
	return strings.TrimSpace(string(out))
}
