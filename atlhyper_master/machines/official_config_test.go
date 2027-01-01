package machines

import (
	"flag"
	"os"
	"path/filepath"
	"testing"

	"AtlHyper/atlhyper_agent/machineconfig"
)

var rewrite = flag.Bool("rewrite", false, "把给官方程序用的配置重新录一遍")

// 以前装着、没有再跑一次命令的机器：上面是官方程序，它们要的配置一个字都不能变
func TestCollectorConfig_ForOfficialProgramsStaysTheSame(t *testing.T) {
	collect := Collect{Logs: LogsWarning, Docker: true, Apps: true, Files: []string{"/var/log/a.log", "/srv/$x/*.log"}}
	for name, tc := range map[string]struct {
		collect Collect
		part    machineconfig.OfficialPart
	}{
		"machine": {collect, machineconfig.OfficialPart{}}, "machine-all-logs": {Collect{Logs: LogsAll, Files: []string{}}, machineconfig.OfficialPart{}}, "machine-no-journal": {collect, machineconfig.OfficialPart{NoJournal: true}},
		"machine-nothing-more": {NothingMore(), machineconfig.OfficialPart{}}, "docker": {collect, machineconfig.OfficialPart{Docker: true}},
		"apps": {collect, machineconfig.OfficialPart{Apps: true}}, "apps-docker": {collect, machineconfig.OfficialPart{Apps: true, Bridge: true}},
	} {
		got, err := machineconfig.RenderOfficial(tc.collect.plan(), tc.part)
		if err != nil {
			t.Fatal(err)
		}
		file := filepath.Join("testdata", "official-"+name+".yaml")
		if *rewrite {
			if err := os.WriteFile(file, got, 0o644); err != nil {
				t.Fatal(err)
			}
			continue
		}
		want, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		if string(got) != string(want) {
			t.Errorf("%s 变了：\n%s", name, got)
		}
	}
}

// 一批装得进主控一批收得下的：超过的会被当场丢掉
func TestLogBatch_FitsTheMaster(t *testing.T) {
	if machineconfig.LogsPerBatch*machineconfig.MaxLogLine > maxBatchBytes {
		t.Errorf("一批最多 %d 字节，主控只收 %d", machineconfig.LogsPerBatch*machineconfig.MaxLogLine, maxBatchBytes)
	}
}
