package gateway

import (
	"fmt"
	"io"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/httprate"

	"AtlHyper/atlhyper_agent/machineconfig"
	"AtlHyper/atlhyper_master_v2/agentsdk/clustertoken"
	"AtlHyper/atlhyper_master_v2/gateway/clientip"
	"AtlHyper/atlhyper_master_v2/machines"
	"AtlHyper/common/logger"
	"AtlHyper/model_v3/agentproto"
	"AtlHyper/model_v3/machine"
)

// 不在 K8s 里的机器来的几处：安装脚本，与装好之后送数据、要配置、问收到没有。
//
//	GET  /machines/install.sh  安装脚本；不用登录，里面没有凭证，也没有这一套的信息
//	GET  /machines/install.sh.release  它的说明：什么时候的、校验和、签名；这个主控的脚本没有签名时没有。装着的程序核对过再跑
//	GET  /machines/atlhyper-agent-linux-amd64.gz（-linux-arm64、-darwin-arm64）  机器上跑的程序；同样不用登录
//	GET  /machines/atlhyper-agent-linux-amd64.release（另两种一样）  它的发布说明：哪一版、校验和、签名
//	POST /ingest/v1/metrics    送指标（OTLP/HTTP）；/ingest/v1/logs 送日志
//	POST /ingest/apps/v1/traces（/metrics、/logs）  那台机器上的应用送给本机采集器的，由它转来
//	GET  /ingest/v1/plan       这台机器上收什么（安装脚本据此给权限，机器上的 Agent 隔一会儿来看一次）
//	GET  /ingest/v1/config     早先装着官方采集器的机器要的配置；part=docker 是看 Docker 的那一份，part=apps 是收应用的那一份（part=apps-docker 另开在 Docker 的网桥上），without=journal 是读不了系统日志时的
//	POST /ingest/v1/installed  机器上现在怎样：照哪一份收的、哪些读不了、程序是哪一版
//	GET  /ingest/v1/status     令牌是哪一台的、Station 在不在取、什么时候收到过（安装脚本用；刚换上新程序的 Agent 看自己的指标到没到）
//
// 除了脚本与程序，都凭这台机器自己的令牌，只能送、只看得到它自己的这几样。给网页与接口用的中间件一样都不经过：
//
//	来源地址 → 按地址限次 → 核对令牌（在内存里认，不查库）→ 按机器限次 → 占位 → 读请求体
//
// 机器上的采集器只在 429、502、503、504 时留着重送，别的当场丢掉：⛔ 暂时的问题不能回 500、404

const (
	installScriptPath        = machine.ProgramsPath + machine.InstallScriptFile
	installScriptReleasePath = machine.ProgramsPath + machine.InstallScriptRelease
)

// 限次（每分钟）。很多台机器可能从同一个地址来（入口的代理、公司的出口），按地址的只挡乱来的；
// 认出是哪台之后按机器限：平时一分钟 4 次，断开之后补传时最多这么快
const (
	ingestPerSource  = 6000
	ingestPerMachine = 300 // 每一种各算各的：日志、应用的再多，也不能让指标送不进来
	scriptPerSource  = 60
)

// 收不了时让机器隔多久再来
const (
	retryAfterNoStation = 20 * time.Second
	retryAfterBusy      = 5 * time.Second
)

// MachineDoorConfig 机器那一侧要的
type MachineDoorConfig struct {
	Machines       machines.Intake
	ClientIPHeader string
	// ProgramPath 给一种机器用的程序放在哪；没有给用主控带着的
	ProgramPath func(machine.Platform) string
	// ReleasePath 它的发布说明放在哪；没有给用主控带着的
	ReleasePath func(machine.Platform) string
	// ScriptRelease 安装脚本的说明，没有签名的为空；没有给用主控带着的
	ScriptRelease func() []byte
}

var machineDoorLog = logger.Module("MachineDoor")

// isMachinePath 归机器那一侧的地址：下面认不出的也归它，⛔ 不能让网页接走，采集器会把一页 HTML 当成收下了
func isMachinePath(path string) bool {
	for _, own := range []string{machines.IngestPrefix, "/machines"} {
		if path == own || strings.HasPrefix(path, own+"/") {
			return true
		}
	}
	return false
}

// askingItself 限次时安装脚本问的那几处算一类
const askingItself = "self"

type machineDoor struct {
	machines   machines.Intake
	perMachine *httprate.RateLimiter
}

func newMachineDoor(cfg MachineDoorConfig) http.Handler {
	if cfg.ProgramPath == nil {
		cfg.ProgramPath = machines.Programs.Path
	}
	if cfg.ReleasePath == nil {
		cfg.ReleasePath = machines.Programs.ReleasePath
	}
	if cfg.ScriptRelease == nil {
		cfg.ScriptRelease = machines.InstallScriptRelease
	}
	d := &machineDoor{machines: cfg.Machines, perMachine: httprate.NewRateLimiter(ingestPerMachine, time.Minute)}
	bySource := func(perMinute int) func(http.Handler) http.Handler {
		return httprate.Limit(perMinute, time.Minute, httprate.WithKeyFuncs(func(r *http.Request) (string, error) {
			return clientip.RateKey(r, cfg.ClientIPHeader), nil
		}))
	}
	ingest := http.NewServeMux()
	ingest.HandleFunc("POST "+machines.IngestPrefix+"/v1/metrics", d.upload(agentproto.SignalMetrics))
	ingest.HandleFunc("POST "+machines.IngestPrefix+"/v1/logs", d.upload(agentproto.SignalLogs))
	ingest.HandleFunc("POST "+machines.IngestAppsPrefix+"/v1/traces", d.upload(agentproto.SignalAppTraces))
	ingest.HandleFunc("POST "+machines.IngestAppsPrefix+"/v1/metrics", d.upload(agentproto.SignalAppMetrics))
	ingest.HandleFunc("POST "+machines.IngestAppsPrefix+"/v1/logs", d.upload(agentproto.SignalAppLogs))
	ingest.HandleFunc("GET "+machines.IngestPrefix+"/v1/plan", d.plan)
	ingest.HandleFunc("GET "+machines.IngestPrefix+"/v1/config", d.config)
	ingest.HandleFunc("POST "+machines.IngestPrefix+"/v1/installed", d.installed)
	ingest.HandleFunc("GET "+machines.IngestPrefix+"/v1/status", d.status)

	mux := http.NewServeMux()
	mux.HandleFunc(machines.IngestPrefix, http.NotFound) // 不写时它会转到后面带斜杠的
	mux.Handle(machines.IngestPrefix+"/", bySource(ingestPerSource)(ingest))
	mux.Handle("GET "+installScriptPath, bySource(scriptPerSource)(http.HandlerFunc(installScript)))
	mux.Handle("GET "+installScriptReleasePath, bySource(scriptPerSource)(installScriptRelease(cfg.ScriptRelease)))
	for _, platform := range machines.ProgramPlatforms {
		mux.Handle("GET "+machine.ProgramsPath+platform.ProgramFile(), bySource(scriptPerSource)(download(cfg.ProgramPath(platform), "application/gzip")))
		mux.Handle("GET "+machine.ProgramsPath+platform.ReleaseFile(), bySource(scriptPerSource)(download(cfg.ReleasePath(platform), "text/plain; charset=utf-8")))
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		mux.ServeHTTP(w, r)
	})
}

// identify 核对令牌、按机器与来做什么限次；不行时已经回答了，ok 为假
func (d *machineDoor) identify(w http.ResponseWriter, r *http.Request, what string) (m machines.Machine, ok bool) {
	m, ok = d.machines.Identify(clustertoken.FromBearerHeader(r.Header.Get("Authorization")))
	if !ok {
		http.Error(w, "unknown token: it was replaced, or this machine was removed", http.StatusUnauthorized)
		return m, false
	}
	return m, !d.perMachine.RespondOnLimit(w, r, m.ID+"/"+what)
}

// upload 收一批。Station 说存下了才回 200
func (d *machineDoor) upload(signal string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		m, ok := d.identify(w, r, signal)
		if !ok {
			return
		}
		result := d.machines.Receive(r.Context(), m, machines.Upload{
			Signal: signal, ContentType: r.Header.Get("Content-Type"), ContentEncoding: r.Header.Get("Content-Encoding"), Size: r.ContentLength, Body: r.Body,
		})
		switch result {
		case machines.UploadStored:
			w.Header().Set("Content-Type", r.Header.Get("Content-Type"))
			w.WriteHeader(result.StatusCode()) // 空的回答就是「全部收下」（OTLP/HTTP）
			return
		case machines.UploadNoStation:
			w.Header().Set("Retry-After", seconds(retryAfterNoStation))
		case machines.UploadLater:
			w.Header().Set("Retry-After", seconds(retryAfterBusy))
		}
		machineDoorLog.Debug("这一批没有收下", "machine", m.Name, "cluster", m.ClusterID, "signal", signal, "bytes", r.ContentLength, "status", result.StatusCode())
		http.Error(w, http.StatusText(result.StatusCode()), result.StatusCode())
	}
}

func seconds(d time.Duration) string { return strconv.Itoa(int(d.Seconds())) }

// plan 这台机器上收什么，几行「键=值」
func (d *machineDoor) plan(w http.ResponseWriter, r *http.Request) {
	m, ok := d.identify(w, r, askingItself)
	if !ok {
		return
	}
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	_, _ = io.WriteString(w, d.machines.CollectPlan(m))
}

// maxInstalled 机器送来的那几行最多多大
const maxInstalled = 16 << 10

// installed 机器上现在怎样（machine.Report）
func (d *machineDoor) installed(w http.ResponseWriter, r *http.Request) {
	m, ok := d.identify(w, r, askingItself)
	if !ok {
		return
	}
	report, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxInstalled))
	if err == nil {
		err = d.machines.NoteInstalled(r.Context(), m, string(report))
	}
	if err != nil {
		machineDoorLog.Warn("没记下机器上装的是什么", "machine", m.Name, "err", err)
		http.Error(w, "cannot take this report", http.StatusBadRequest)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// config 早先装着官方采集器的机器要的配置
func (d *machineDoor) config(w http.ResponseWriter, r *http.Request) {
	m, ok := d.identify(w, r, askingItself)
	if !ok {
		return
	}
	q := r.URL.Query()
	content, err := d.machines.CollectorConfig(m, machineconfig.OfficialPart{Docker: q.Get("part") == "docker", Apps: q.Get("part") == "apps" || q.Get("part") == "apps-docker", Bridge: q.Get("part") == "apps-docker", NoJournal: q.Get("without") == "journal"})
	if err != nil {
		machineDoorLog.Error("生成机器的采集器配置失败", "machine", m.Name, "err", err)
		http.Error(w, "cannot render the configuration", http.StatusServiceUnavailable)
		return
	}
	w.Header().Set("Content-Type", "application/yaml")
	_, _ = w.Write(content)
}

// status 给安装脚本看的几行「键=值」
func (d *machineDoor) status(w http.ResponseWriter, r *http.Request) {
	m, ok := d.identify(w, r, askingItself)
	if !ok {
		return
	}
	at := func(t time.Time) string {
		if t.IsZero() {
			return "never"
		}
		return strconv.FormatInt(t.Unix(), 10)
	}
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	fmt.Fprintf(w, "machine=%s\nstation=%t\nreceived=%s\nmetrics=%s\n", m.Name, d.machines.StationReady(m.ClusterID), at(m.LastSeenAt), at(m.MetricsAt))
}

// installScript 安装脚本
func installScript(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "text/x-shellscript; charset=utf-8")
	_, _ = w.Write(machines.InstallScript())
}

// installScriptRelease 安装脚本的说明
func installScriptRelease(release func() []byte) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		content := release()
		if len(content) == 0 {
			http.Error(w, "the installation script of this AtlHyper is not signed", http.StatusNotFound)
			return
		}
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		_, _ = w.Write(content)
	}
}

// downloadTime 下载程序最多给多久：几十 MB，网关平常的写时限在慢的线路上不够
const downloadTime = 15 * time.Minute

// download 机器上跑的程序（压缩着，可以接着上次断的地方下载）与它的发布说明
func download(file, contentType string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		f, err := os.Open(file)
		if err != nil {
			machineDoorLog.Warn("有机器来下载，这个主控没有带", "file", file, "err", err)
			http.Error(w, "this AtlHyper does not carry the program for machines", http.StatusNotFound)
			return
		}
		defer f.Close()
		_ = http.NewResponseController(w).SetWriteDeadline(time.Now().Add(downloadTime)) // 不支持时按网关的
		w.Header().Set("Content-Type", contentType)
		http.ServeContent(w, r, "", time.Time{}, f)
	}
}
