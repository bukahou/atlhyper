package main

import (
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"sync"
	"time"
)

// load 发请求的那一个：POST /send?url=…&count=…&slow=…&fail=…&perSecond=… 发完才回，回的是各种状态码各几个。
// 慢的与失败的匀着放在中间，不挤在一头
type load struct{ client *http.Client }

func newLoad() http.Handler {
	// 每个请求各连一次：与真的访客一样，入口换过之后也不会一直用旧的连接
	l := load{client: &http.Client{Timeout: 10 * time.Second, Transport: &http.Transport{DisableKeepAlives: true}}}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(http.ResponseWriter, *http.Request) {})
	mux.HandleFunc("POST /send", l.send)
	return mux
}

type sendResult struct {
	Statuses map[string]int `json:"statuses"` // 状态码 → 几个；没有收到回应的记在 error 下
	Error    string         `json:"error,omitempty"`
}

func (l load) send(w http.ResponseWriter, r *http.Request) {
	number := func(name string) int {
		n, _ := strconv.Atoi(r.FormValue(name))
		return n
	}
	target, err := url.Parse(r.FormValue("url"))
	count, slow, fail, perSecond := number("count"), number("slow"), number("fail"), number("perSecond")
	if err != nil || target.Host == "" || count < 1 || perSecond < 1 || slow+fail > count {
		http.Error(w, "url, count, perSecond", http.StatusBadRequest)
		return
	}
	var (
		mu  sync.Mutex
		wg  sync.WaitGroup
		out = sendResult{Statuses: map[string]int{}}
	)
	tick := time.NewTicker(time.Second / time.Duration(perSecond))
	defer tick.Stop()
	for i := range count {
		select {
		case <-r.Context().Done():
			return
		case <-tick.C:
		}
		wg.Go(func() {
			status, err := l.get(target.JoinPath(pathOf(i, count, slow, fail)).String())
			mu.Lock()
			defer mu.Unlock()
			out.Statuses[status]++
			if err != nil {
				out.Error = err.Error()
			}
		})
	}
	wg.Wait()
	_ = json.NewEncoder(w).Encode(out)
}

func (l load) get(url string) (string, error) {
	resp, err := l.client.Get(url)
	if err != nil {
		return "error", err
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, resp.Body)
	return strconv.Itoa(resp.StatusCode), nil
}

// pathOf 第 i 个请求走哪条路径：先把慢的匀着放，再在剩下的里面匀着放失败的
func pathOf(i, count, slow, fail int) string {
	if spread(i, count, slow) {
		return "/slow"
	}
	if rest := i - before(i, count, slow); spread(rest, count-slow, fail) {
		return "/fail"
	}
	return "/"
}

// before 前 i 个里放了几个；spread 第 i 个是不是其中一个。total 个里匀着放 n 个
func before(i, total, n int) int {
	if total == 0 {
		return 0
	}
	return i * n / total
}

func spread(i, total, n int) bool { return before(i+1, total, n) > before(i, total, n) }
