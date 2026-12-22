package command

import (
	"fmt"
	"slices"

	"AtlHyper/model_v3/command"
)

// expectKinds 能核对期望的对象类型（与写动作的三种工作负载一致）
var expectKinds = []string{"Deployment", "StatefulSet", "DaemonSet"}

// checkExpectKind 写指令带着期望的对象、而这种对象核对不了时不执行。
// 期望本身（UID / generation）由真正写的那一步核对：读对象、比对、写入是一气的，中间对象变了也不会写错
// （见 sdk 的 guardedPatch，护栏由 cmd.Guard 交给它）。不带期望的（旧版 Master、页面直接下发的操作）照常执行
func checkExpectKind(cmd *command.Command) error {
	if !command.IsWriteAction(cmd.Action) || cmd.Expect.IsZero() || slices.Contains(expectKinds, cmd.Kind) {
		return nil
	}
	return fmt.Errorf("指令期望的对象类型 %q 核对不了，未执行", cmd.Kind)
}
