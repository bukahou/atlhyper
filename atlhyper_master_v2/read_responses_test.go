package atlhyper_master_v2

import (
	"bytes"
	"cmp"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"AtlHyper/atlhyper_master/api/gateway"
	"AtlHyper/atlhyper_master/shared/goldenfile"
)

var updateReadResponses = flag.Bool("update-read-responses", false, "按现在的代码重写 testdata/read_responses 里的对照文件")

// 每一个 GET 接口（规格里有的都在），用同一份假数据问一遍，状态码与返回内容和对照文件逐行相同。
// 主控是 NewMaster 装配的真的那一个、真的库，经它自己的端口问；新加的 GET 自动进来。
// 假数据按类型填满（sampler），要核对的是每个字段照原样送出来了，不是数字像不像真的
func TestReadResponses_SameAsRecorded(t *testing.T) {
	dbPath, port := filepath.Join(t.TempDir(), "main.db"), freePort(t)
	operations := readOperations(t)
	local := time.Local
	time.Local = time.UTC // 结果里的时刻不随机器的时区变
	defer func() { time.Local = local }()
	cleanConfig(t, dbPath, port)
	files := map[string]*strings.Builder{}
	synctest.Test(t, func(t *testing.T) {
		r := newReadRig(t)
		r.play(2*time.Minute, 10*time.Second)
		// 起了端口之后假时钟不再走：等网络的协程在，时间停在这一刻
		if err := r.m.gateway.Start(); err != nil {
			t.Fatal(err)
		}
		c := &readClient{t: t, base: fmt.Sprintf("http://127.0.0.1:%d", port), http: &http.Client{Transport: &http.Transport{DisableKeepAlives: true}}}
		c.signIn()
		for _, op := range operations {
			name := readGroup(op.path)
			if files[name] == nil {
				files[name] = &strings.Builder{}
			}
			files[name].WriteString(c.record(op))
		}
		for key := range r.unanswered {
			t.Errorf("样例里没有这种查询的结果，在 stationAnswer 里补一份：%s", key)
		}
		r.stop()
	})
	for name, text := range files {
		goldenfile.Check(t, "testdata/read_responses/"+name+".golden", text.String(), *updateReadResponses, "go test . -run TestReadResponses_SameAsRecorded -update-read-responses")
	}
}

type readOperation struct{ path, query string }

// readOperations 登记着的全部 GET（与接口规格逐条相同，由网关的规格守卫核对），按路径排好；参数照 readNeeds 与 readParams 填
func readOperations(t *testing.T) []readOperation {
	t.Helper()
	needs := map[string]string{}
	for names, paths := range readNeeds {
		for _, path := range paths {
			needs[path] = names
		}
	}
	var out []readOperation
	for _, route := range gateway.FullRouteTable() {
		if route.Method != http.MethodGet {
			continue
		}
		query := url.Values{"cluster_id": {readCluster}}
		for name := range strings.FieldsSeq(needs[route.Path]) {
			query.Set(name, readParam(route.Path, name))
		}
		delete(needs, route.Path)
		out = append(out, readOperation{route.Path, query.Encode()})
	}
	for path := range needs {
		t.Errorf("readNeeds 里的 %s 已经没有这个接口了，去掉", path)
	}
	slices.SortFunc(out, func(a, b readOperation) int { return cmp.Compare(a.path, b.path) })
	if len(out) < 150 {
		t.Fatalf("只列出 %d 个 GET，列的办法可能失效了", len(out))
	}
	return out
}

func readParam(path, name string) string {
	if v, ok := readParams[path+" "+name]; ok {
		return v
	}
	return readParams[name]
}

// readGroup 放进哪一份对照文件：/api/v2 后面的第一段
func readGroup(path string) string {
	return strings.Split(strings.TrimPrefix(strings.TrimPrefix(strings.TrimPrefix(path, "/"), "api/"), "v2/"), "/")[0]
}

type readClient struct {
	t     *testing.T
	base  string
	http  *http.Client
	token string
}

func (c *readClient) do(method, path string, body io.Reader) (int, http.Header, []byte) {
	c.t.Helper()
	req, err := http.NewRequest(method, c.base+path, body)
	if err != nil {
		c.t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	if c.token != "" {
		req.Header.Set("Authorization", "Bearer "+c.token)
	}
	resp, err := c.http.Do(req)
	if err != nil {
		c.t.Fatal(err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		c.t.Fatal(err)
	}
	return resp.StatusCode, resp.Header, raw
}

func (c *readClient) signIn() {
	status, _, raw := c.do(http.MethodPost, "/api/v2/user/login", strings.NewReader(`{"username":"ops","password":"`+readAdminPassword+`"}`))
	var body struct {
		Data struct {
			Token string `json:"accessToken"`
		} `json:"data"`
	}
	if err := json.Unmarshal(raw, &body); status != http.StatusOK || err != nil || body.Data.Token == "" {
		c.t.Fatalf("管理员登录：%d %s", status, raw)
	}
	c.token = body.Data.Token
}

var randomID = regexp.MustCompile(`[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}`)

// maskRandomIDs 随机生成的编号每次不同：换成这一段里第几个
func maskRandomIDs(text string) string {
	seen := map[string]string{}
	return randomID.ReplaceAllStringFunc(text, func(id string) string {
		if seen[id] == "" {
			seen[id] = fmt.Sprintf("<随机编号 %d>", len(seen)+1)
		}
		return seen[id]
	})
}

var pathParam = regexp.MustCompile(`\{([^}]+)\}`)

// record 问一个接口，写成「地址、状态码、缩进好的 JSON」
func (c *readClient) record(op readOperation) string {
	c.t.Helper()
	path := pathParam.ReplaceAllStringFunc(op.path, func(p string) string { return url.PathEscape(readParam(op.path, strings.Trim(p, "{}"))) })
	if op.query != "" {
		path += "?" + op.query
	}
	status, header, raw := c.do(http.MethodGet, path, nil)
	var b strings.Builder
	fmt.Fprintf(&b, "=== GET %s → %d ===\n", op.path, status)
	var value any
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	if err := dec.Decode(&value); err != nil {
		fmt.Fprintf(&b, "不是 JSON：%s，%d 字节，跳到 %q\n\n", header.Get("Content-Type"), len(raw), header.Get("Location"))
		return b.String()
	}
	text, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		c.t.Fatal(err)
	}
	b.WriteString(maskRandomIDs(string(text)) + "\n\n")
	return b.String()
}
