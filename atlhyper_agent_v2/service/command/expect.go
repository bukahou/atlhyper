package command

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"AtlHyper/model_v3/command"
)

// expectKinds 写之前能核对期望的对象类型（与写动作的三种工作负载一致）
var expectKinds = []string{"Deployment", "StatefulSet", "DaemonSet"}

// checkExpect 写指令带着期望的对象（UID / generation）时，真正写之前直接读一次对象比对：
// 执行方自己守门，不假设 Master 核对之后到这里对象没变。返回空串 = 可以写；否则是失败类别与原因，不写。
//   - 不是期望的那一个：UID 不同 → target_replaced，generation 不同 → target_changed；
//   - 读不到对象（不在、没权限、连不上）：按读的错误归类，核对不了就不写；
//   - 期望用在核对不了的对象类型上：rejected。
//
// 不带期望（旧版 Master、页面直接下发的操作）不核对，照旧执行。读与写之间还有一次请求的时间，
// 这段时间里的改动由 Master 观察时按现值处理
func (s *commandService) checkExpect(ctx context.Context, cmd *command.Command) (string, error) {
	if !command.IsWriteAction(cmd.Action) || cmd.Expect.IsZero() {
		return "", nil
	}
	if !slices.Contains(expectKinds, cmd.Kind) {
		return command.CodeRejected, fmt.Errorf("指令期望的对象类型 %q 核对不了，未执行", cmd.Kind)
	}
	uid, generation, err := s.genericRepo.WorkloadIdentity(ctx, cmd.Kind, cmd.Namespace, cmd.Name)
	if err != nil {
		return resultCode(err), fmt.Errorf("写之前读对象核对失败，未执行: %w", err)
	}
	switch code := cmd.Expect.Mismatch(uid, generation); code {
	case command.CodeTargetReplaced:
		return code, errors.New("对象已被删掉重建（UID 不是指令期望的），未执行")
	case command.CodeTargetChanged:
		return code, fmt.Errorf("对象的设定在下发之后被改过（generation %d，指令期望 %d），未执行", generation, *cmd.Expect.Generation)
	}
	return "", nil
}
