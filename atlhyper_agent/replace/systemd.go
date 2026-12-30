package replace

import (
	"bytes"
	"context"
	"fmt"
	"os/exec"
	"strings"
)

// systemdService 用 systemctl 管的一个服务
type systemdService struct{ unit string }

func (s systemdService) Restart(ctx context.Context) error {
	_, err := s.systemctl(ctx, "restart", s.unit)
	return err
}

func (s systemdService) Exited(ctx context.Context) (bool, error) {
	state, err := s.systemctl(ctx, "show", "--property=SubState", "--value", s.unit)
	return hasExited(state), err
}

// hasExited 服务写着 Restart=always：自己退出的，隔十秒再起，那十秒里是 auto-restart
func hasExited(subState string) bool {
	return strings.HasPrefix(subState, "auto-restart") || subState == "failed" || subState == "dead"
}

func (s systemdService) systemctl(ctx context.Context, args ...string) (string, error) {
	command := exec.CommandContext(ctx, "systemctl", args...)
	var said bytes.Buffer
	command.Stderr = &said
	out, err := command.Output()
	if err != nil {
		return "", fmt.Errorf("systemctl %s：%w：%s", args[0], err, bytes.TrimSpace(said.Bytes()))
	}
	return strings.TrimSpace(string(out)), nil
}
