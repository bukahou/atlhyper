package infra

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	"AtlHyper/api/contract"
	"AtlHyper/atlhyper_master/api/gateway/middleware"
	"AtlHyper/atlhyper_master/machines"
	"AtlHyper/atlhyper_master/machines/containers"
	"AtlHyper/atlhyper_master/machines/scripts"
	"AtlHyper/atlhyper_master/machines/updates"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/shared/phrases"
	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/model/machine"
	"AtlHyper/model/metrics"
)

type fakeMachinesAPI struct {
	list   model.MachineList
	detail *model.MachineDetail
	err    error
	asked  string
}

func (f *fakeMachinesAPI) ListMachines(_ context.Context, clusterID string) (*model.MachineList, error) {
	f.asked = clusterID
	return &f.list, f.err
}
func (f *fakeMachinesAPI) GetMachine(context.Context, string) (*model.MachineDetail, error) {
	return f.detail, nil
}

const placeholderToken = "atlm_placeholder-not-real"

func (f *fakeMachinesAPI) done(asked string) (machines.Machine, string, error) {
	f.asked = asked
	return machines.Machine{ID: "m1", ClusterID: "c1", Name: "backup-01"}, placeholderToken, f.err
}
func (f *fakeMachinesAPI) Add(_ context.Context, clusterID, name string, sometimesOff bool, collect machines.Collect, by string) (machines.Machine, string, error) {
	return f.done(strings.Join([]string{"add", clusterID, name, map[bool]string{true: "off", false: "on"}[sometimesOff], fmt.Sprint(collect), by}, " "))
}
func (f *fakeMachinesAPI) SetSometimesOff(_ context.Context, id string, sometimesOff bool) (machines.Machine, error) {
	m, _, err := f.done("set " + id + map[bool]string{true: " off", false: " on"}[sometimesOff])
	return m, err
}
func (f *fakeMachinesAPI) SetCollect(_ context.Context, id string, collect machines.Collect) (machines.Machine, error) {
	m, _, err := f.done("collect " + id + " " + fmt.Sprint(collect))
	return m, err
}
func (f *fakeMachinesAPI) RotateToken(_ context.Context, id string) (machines.Machine, string, error) {
	return f.done("rotate " + id)
}
func (f *fakeMachinesAPI) Revoke(_ context.Context, id string) (machines.Machine, error) {
	m, _, err := f.done("revoke " + id)
	return m, err
}

func (f *fakeMachinesAPI) SetItemQuiet(_ context.Context, id string, item database.MachineItemRef, quiet bool) (machines.Machine, error) {
	m, _, err := f.done(strings.Join([]string{"quiet", id, item.Kind, item.Name, item.Owner, strconv.FormatBool(quiet)}, " "))
	return m, err
}

func (f *fakeMachinesAPI) UpdateProgram(_ context.Context, id, by string) (machines.Machine, error) {
	m, _, err := f.done("update " + id + " " + by)
	return m, err
}
func (f *fakeMachinesAPI) UpdateAllPrograms(_ context.Context, clusterID, by string) (int, error) {
	_, _, err := f.done("update all " + clusterID + " " + by)
	return 3, err
}
func (f *fakeMachinesAPI) SetAutoUpdate(_ context.Context, clusterID string, on bool) error {
	_, _, err := f.done("auto " + clusterID + " " + strconv.FormatBool(on))
	return err
}

func filledMachines(t *testing.T) *fakeMachinesAPI {
	t.Helper()
	f := &fakeMachinesAPI{detail: &model.MachineDetail{}}
	samples := []any{model.HealthReaderOK, model.HealthFixRerunInstall, model.HealthFailing, model.HealthPartDisk, model.WearEstimated, model.DiskUnread("usb"), model.MachineOK, model.LacksMac, model.LacksDocker, model.LacksDiskBusy, model.GaugeDisk, model.UsualHigher, model.GaugeAbsentPending, model.MachineIntakeReady, model.ToneWarn, model.HardwareWarn, metrics.ProfileRaspi5, model.NodeChartMemPressure, model.NICDropped, model.ScriptFailed, model.MachineReadOK, model.MachineDockerOK, model.ContainerStopped, model.DiskRoleData, model.DiskOutlookState(model.CapacityEtaDays),
		model.MachineProgramState(machines.ProgramByCommand), model.MachineProgramWhy(machines.WhyUnsigned), model.MachineUpdatePhase(updates.Failed), model.MachineUpdateReason(machine.ReasonExited)}
	contract.Fill(&f.list, samples...)
	contract.Fill(f.detail, samples...)
	f.detail.Notes = []model.Phrase{model.NewPhrase(phrases.CodeNodeOOMKilled, map[string]any{"count": 2, "hours": 24})}
	at := "2026-12-29T05:59:48Z"
	for _, m := range []*model.MachineView{&f.list.Machines[0], &f.detail.Machine} {
		m.Collect.Logs, m.Reads[0].What = "warning", model.MachineReadsFile
		m.CreatedAt, m.TokenIssuedAt, m.LastSeenAt, m.SilentSince = at, at, &at, &at
	}
	for _, m := range []*model.MachineView{&f.detail.Machine, &f.list.Machines[0]} {
		m.Program.Update.AskedAt, m.Program.Update.PhaseAt = at, at
	}
	f.list.Updates.BuiltAt = &at
	f.detail.Scripts[0].Kind, f.detail.Scripts[0].Judging, f.detail.Scripts[0].LastStartAt, f.detail.Scripts[0].ExpectedAt = "timer", string(scripts.JudgingOn), &at, &at
	f.detail.Containers[0].StoppedAt, f.detail.Containers[0].WhyQuiet, f.detail.LogDrop.LastAt = &at, string(containers.WhyTogether), at
	f.detail.Apps.Services[0].LastSeenAt, f.detail.Apps.Drops[0].LastAt, f.detail.Apps.Drops[0].Kind = at, at, machine.AppTraces
	f.detail.Silences[0].StartedAt, f.detail.Silences[0].EndedAt = at, &at
	return f
}

func serveMachines(f *fakeMachinesAPI, level int, method, path, body string) *httptest.ResponseRecorder {
	h, mux := NewMachinesHandler(f, f), http.NewServeMux()
	mux.HandleFunc("GET /api/v2/machines", h.List)
	mux.HandleFunc("POST /api/v2/machines", h.Add)
	mux.HandleFunc("GET /api/v2/machines/{id}", h.Get)
	mux.HandleFunc("PUT /api/v2/machines/{id}", h.Update)
	mux.HandleFunc("DELETE /api/v2/machines/{id}", h.Remove)
	mux.HandleFunc("POST /api/v2/machines/{id}/token", h.RotateToken)
	mux.HandleFunc("PUT /api/v2/machines/{id}/items/quiet", h.SetItemQuiet)
	mux.HandleFunc("POST /api/v2/machines/{id}/program/update", h.UpdateProgram)
	mux.HandleFunc("POST /api/v2/machines/programs/update", h.UpdateAllPrograms)
	mux.HandleFunc("PUT /api/v2/machines/programs/auto-update", h.SetAutoUpdate)
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	mux.ServeHTTP(rec, req.WithContext(middleware.WithPrincipal(req.Context(), middleware.Principal{Level: level})))
	return rec
}

func TestMachines_MatchSpec(t *testing.T) {
	f := filledMachines(t)
	for _, c := range []struct {
		method, path, body string
		status             int
		asked              string
	}{
		{"GET", "/api/v2/machines?cluster_id=c1", "", 200, "c1"},
		{"GET", "/api/v2/machines/m1", "", 200, ""},
		{"POST", "/api/v2/machines", `{"clusterId":"c1","name":"backup-01","sometimesOff":true,"collect":{"logs":"warning","docker":true,"files":["/var/log/a.log"],"apps":true}}`, 201, "add c1 backup-01 off {warning true [/var/log/a.log] true false} "},
		{"PUT", "/api/v2/machines/m1", `{"sometimesOff":false}`, 204, "set m1 on"},
		{"PUT", "/api/v2/machines/m1", `{"collect":{"logs":"off","docker":false,"files":[],"programs":true}}`, 204, "collect m1 {off false [] false false}"},
		{"PUT", "/api/v2/machines/m1", `{"collect":{"logs":"off","docker":false,"files":[],"programs":false}}`, 204, "collect m1 {off false [] false true}"},
		{"PUT", "/api/v2/machines/m1", `{"collect":{"logs":"off","docker":false,"files":[]}}`, 400, ""},
		{"PUT", "/api/v2/machines/m1", `{}`, 400, ""},
		{"PUT", "/api/v2/machines/m1", `{"sometimesOff":false,"collect":{"logs":"off","docker":false,"files":[]}}`, 400, ""},
		{"PUT", "/api/v2/machines/m1/items/quiet", `{"kind":"cron","name":"backup","user":"root","quiet":true}`, 204, "quiet m1 cron backup root true"},
		{"PUT", "/api/v2/machines/m1/items/quiet", `{"kind":"container","name":"shop-web","user":"","quiet":false}`, 204, "quiet m1 container shop-web  false"},
		{"PUT", "/api/v2/machines/m1/items/quiet", `{"kind":"cron","name":"backup"}`, 400, ""},
		{"POST", "/api/v2/machines/m1/token", "", 200, "rotate m1"},
		{"DELETE", "/api/v2/machines/m1", "", 204, "revoke m1"},
		{"POST", "/api/v2/machines/m1/program/update", "", 204, "update m1 "},
		{"POST", "/api/v2/machines/programs/update", `{"clusterId":"c1"}`, 200, "update all c1 "},
		{"POST", "/api/v2/machines/programs/update", `{}`, 400, ""},
		{"PUT", "/api/v2/machines/programs/auto-update", `{"clusterId":"c1","enabled":true}`, 204, "auto c1 true"},
		{"PUT", "/api/v2/machines/programs/auto-update", `{"clusterId":"c1"}`, 400, ""},
	} {
		f.asked = ""
		rec := serveMachines(f, middleware.RoleAdmin, c.method, c.path, c.body)
		if rec.Code != c.status || strings.TrimSpace(f.asked) != strings.TrimSpace(c.asked) {
			t.Errorf("%s %s：%d %s，做的是 %q", c.method, c.path, rec.Code, rec.Body, f.asked)
			continue
		}
		path, _, _ := strings.Cut(strings.Replace(c.path, "/m1", "/{id}", 1), "?")
		if c.status != http.StatusNoContent {
			contract.AssertResponse(t, c.method, path, c.status, rec.Body.Bytes())
		}
		if issued := strings.Contains(rec.Body.String(), placeholderToken); issued != (c.method == "POST" && !strings.Contains(c.path, "program")) {
			t.Errorf("%s %s：响应里有没有令牌 %v", c.method, c.path, issued)
		} else if issued && rec.Header().Get("Cache-Control") != "no-store" {
			t.Errorf("%s %s：带令牌的响应可能被存下来", c.method, c.path)
		}
	}
}

// 哪里不行按字段与原因说；读不懂、缺字段的不当成零值去做
func TestMachines_Refusals(t *testing.T) {
	add := `{"clusterId":"c1","name":"backup-01","sometimesOff":false}`
	for _, c := range []struct {
		name, method, path, body string
		err                      error
		status                   int
		problem                  string
	}{
		{"没有说哪个集群", "GET", "/api/v2/machines", "", nil, 400, ""},
		{"名字不合规矩", "POST", "/api/v2/machines", add, machine.ErrInvalidName, 400, "invalid"},
		{"重名", "POST", "/api/v2/machines", add, machines.ErrNameTaken, 409, "taken"},
		{"到了上限", "POST", "/api/v2/machines", add, database.ErrMachineLimitReached, 409, "too_many"},
		{"没有这个集群", "POST", "/api/v2/machines", add, machines.ErrNoCluster, 404, ""},
		{"多了不认识的字段", "POST", "/api/v2/machines", `{"clusterId":"c1","name":"x","token":"y"}`, nil, 400, ""},
		{"缺 sometimesOff", "PUT", "/api/v2/machines/m1", `{}`, nil, 400, ""},
		{"登记时收什么写得不对", "POST", "/api/v2/machines", add, &machines.CollectError{Path: "/proc/1/environ", Err: machines.ErrFileNotForLog}, 400, "file_not_log"},
		{"改的收什么写得不对", "PUT", "/api/v2/machines/m1", `{"collect":{"logs":"off","docker":false,"files":["a.log"],"programs":true}}`, &machines.CollectError{Path: "a.log", Err: machines.ErrFilePath}, 400, "file_path"},
		{"没有这一台", "PUT", "/api/v2/machines/m1", `{"sometimesOff":true}`, database.ErrMachineNotFound, 404, ""},
		{"吊销没有的", "DELETE", "/api/v2/machines/m1", "", database.ErrMachineNotFound, 404, ""},
		{"现在不能从网页更新", "POST", "/api/v2/machines/m1/program/update", "", machines.ErrCannotUpdate, 409, ""},
		{"没有能换的", "POST", "/api/v2/machines/programs/update", `{"clusterId":"c1"}`, machines.ErrNothingToUpdate, 409, ""},
		{"自动更新：没有这个集群", "PUT", "/api/v2/machines/programs/auto-update", `{"clusterId":"c9","enabled":true}`, machines.ErrNoCluster, 404, ""},
		{"库坏了", "POST", "/api/v2/machines", add, errors.New("disk I/O error"), 500, ""},
	} {
		f := filledMachines(t)
		f.err = c.err
		rec := serveMachines(f, middleware.RoleAdmin, c.method, c.path, c.body)
		var got struct{ Problem, Error string }
		_ = json.Unmarshal(rec.Body.Bytes(), &got)
		if rec.Code != c.status || got.Problem != c.problem || strings.Contains(got.Error, "disk") {
			t.Errorf("%s：%d %s", c.name, rec.Code, rec.Body)
		}
		if c.err == nil && f.asked != "" {
			t.Errorf("%s：还是去做了 %q", c.name, f.asked)
		}
		if collect := (*machines.CollectError)(nil); errors.As(c.err, &collect) { // 页面要知道是哪一条
			contract.AssertResponse(t, c.method, strings.Replace(c.path, "/m1", "/{id}", 1), c.status, rec.Body.Bytes())
		}
	}
	f := filledMachines(t)
	f.detail = nil
	if rec := serveMachines(f, middleware.RoleAdmin, "GET", "/api/v2/machines/m1", ""); rec.Code != 404 {
		t.Errorf("没有这一台：%d", rec.Code)
	}
}

// 没有换成的每一种原因、比出来的每一种结果，规格里都写了
func TestMachines_EveryUpdateReasonInSpec(t *testing.T) {
	f := filledMachines(t)
	program := &f.detail.Machine.Program
	check := func(what string) {
		t.Helper()
		rec := serveMachines(f, middleware.RoleAdmin, "GET", "/api/v2/machines/m1", "")
		t.Run(what, func(t *testing.T) { contract.AssertResponse(t, "GET", "/api/v2/machines/{id}", 200, rec.Body.Bytes()) })
	}
	for _, reason := range append(machine.UpdateReasons(), "") {
		program.Update.Reason = model.MachineUpdateReason(reason)
		check("原因 " + string(reason))
	}
	for _, phase := range []updates.Phase{updates.Queued, updates.Asked, updates.Downloading, updates.Replacing, updates.Done, updates.Failed} {
		program.Update.Phase = model.MachineUpdatePhase(phase)
		check("到了 " + string(phase))
	}
	for _, state := range []machines.ProgramState{machines.ProgramCurrent, machines.ProgramWeb, machines.ProgramByCommand, machines.ProgramNewer, machines.ProgramUnknown} {
		program.State = model.MachineProgramState(state)
		check("比出来 " + string(state))
	}
	for _, why := range []machines.ProgramWhy{"", machines.WhyUnsigned, machines.WhyNoUpdater, machines.WhyTurnedOff} {
		program.Why = model.MachineProgramWhy(why)
		check("为什么 " + string(why))
	}
}

// 谁登记的只给看得了「谁做的」的人
func TestMachines_HidesMaker(t *testing.T) {
	f := filledMachines(t)
	f.detail.Machine.Program.Update.By, f.list.Machines[0].Program.Update.By = "Admin", "Admin"
	f.detail.Machine.CreatedBy, f.list.Machines[0].CreatedBy = "Admin", "Admin"
	for _, path := range []string{"/api/v2/machines?cluster_id=c1", "/api/v2/machines/m1"} {
		if shown := strings.Contains(serveMachines(f, middleware.RoleAdmin, "GET", path, "").Body.String(), "Admin"); !shown {
			t.Errorf("%s：管理员看不到", path)
		}
		if shown := strings.Contains(serveMachines(f, middleware.RoleMember, "GET", path, "").Body.String(), "Admin"); shown {
			t.Errorf("%s：访客看到了是谁登记的", path)
		}
	}
}
