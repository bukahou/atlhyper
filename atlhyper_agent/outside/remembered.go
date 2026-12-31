package outside

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"time"

	"AtlHyper/atlhyper_agent/machineconfig"
	"AtlHyper/model_v3/machine"
)

// rememberedPlan 主控上一次说的收什么，记在盘上：机器重启时连不上主控，照样收、照样存着
func (a *Agent) rememberedPlan() string {
	return filepath.Join(a.settings.inState(machineconfig.StateDir), "plan")
}

func (a *Agent) remember() {
	if err := writeWhole(a.rememberedPlan(), a.plan.Encode()); err != nil {
		log.Warn("没有记下收什么：下次起来时连不上主控就不知道收什么", "err", err)
	}
}

func (a *Agent) recall() {
	content, err := os.ReadFile(a.rememberedPlan())
	if errors.Is(err, fs.ErrNotExist) {
		return
	}
	if err == nil {
		a.plan, err = machine.ParsePlan(string(content))
	}
	if err != nil {
		log.Warn("上一次记下的收什么读不了，等主控说", "err", err)
	}
	a.settling = time.Now()
}

func writeWhole(file, content string) error {
	if err := os.WriteFile(file+".new", []byte(content), 0o644); err != nil {
		return err
	}
	return os.Rename(file+".new", file)
}
