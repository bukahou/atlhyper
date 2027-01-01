package command

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"

	"AtlHyper/atlhyper_master/store/backup"
)

// codeUsage 参数或配置不对时的 error.code（其余的见 backup.Code）
const codeUsage backup.Code = "usage"

// output 把一个子命令的结果写出去
type output struct {
	name           string
	asJSON         bool
	stdout, stderr io.Writer
}

// envelope --json 的输出：成没成都是 stdout 上的这一个对象
type envelope struct {
	Command string     `json:"command"`
	OK      bool       `json:"ok"`
	Result  any        `json:"result,omitempty"`
	Notes   []string   `json:"notes,omitempty"`
	Error   *errorBody `json:"error,omitempty"`
}

type errorBody struct {
	Code    backup.Code `json:"code"`
	Message string      `json:"message"`
	// DataState 还原没做成时数据目录现在的样子
	DataState backup.DataState `json:"dataState,omitempty"`
}

func (o output) done(result any, text string) int {
	if o.asJSON {
		return o.writeJSON(envelope{Command: o.name, OK: true, Result: result, Notes: notesFor(o.name)}, exitOK)
	}
	fmt.Fprint(o.stdout, text)
	for _, note := range notesFor(o.name) {
		fmt.Fprintln(o.stdout, note)
	}
	return exitOK
}

func (o output) failed(err error) int {
	body := errorBody{Code: backup.CodeFailed, Message: err.Error()}
	var problem *backup.Problem
	if errors.As(err, &problem) {
		body = errorBody{Code: problem.Code, Message: problem.Error(), DataState: problem.Data}
	}
	exit := exitCodeOf(body.Code)
	if o.asJSON {
		return o.writeJSON(envelope{Command: o.name, Error: &body}, exit)
	}
	fmt.Fprintf(o.stderr, "没有做成：%s\n", body.Message)
	if state := dataStateText(body.DataState); state != "" {
		fmt.Fprintln(o.stderr, state)
	}
	return exit
}

func (o output) usageError(err error) int {
	if o.asJSON {
		return o.writeJSON(envelope{Command: o.name, Error: &errorBody{Code: codeUsage, Message: err.Error()}}, exitUsage)
	}
	fmt.Fprintf(o.stderr, "%s\n用法见 --help\n", err)
	return exitUsage
}

func (o output) writeJSON(e envelope, exit int) int {
	encoder := json.NewEncoder(o.stdout)
	encoder.SetEscapeHTML(false)
	if err := encoder.Encode(e); err != nil {
		fmt.Fprintf(o.stderr, "结果写不出去：%v\n", err)
		return max(exit, exitFailed)
	}
	return exit
}

func exitCodeOf(code backup.Code) int {
	switch code {
	case backup.CodeTargetExists, backup.CodeNoSpace, backup.CodeDatabaseMissing, backup.CodeDatabaseInUse,
		backup.CodeRestoreRunning, backup.CodeBackupNewer, backup.CodeOwnerMismatch, backup.CodeUnsupported:
		return exitRefused
	case backup.CodeBackupInvalid, backup.CodeDatabaseDamaged:
		return exitBadData
	case backup.CodeRestoreHalfDone:
		return exitHalfDone
	}
	return exitFailed
}

func dataStateText(state backup.DataState) string {
	switch state {
	case backup.DataUnchanged:
		return "数据目录和还原之前一样。"
	case backup.DataUnfinished:
		return "数据目录停在一半，主控现在会拒绝启动。"
	case backup.DataRestored:
		return "库已经换成备份里的，可以启动主控。"
	}
	return ""
}

// notesFor 做成之后总要说的
func notesFor(name string) []string {
	switch name {
	case nameBackup:
		return []string{backup.SensitiveNote, backup.KeyNote}
	case nameRestore:
		return []string{
			"启动主控时要用做备份那时的 MASTER_ENCRYPTION_KEY，密钥对不上时主控会拒绝启动",
			"备份之后吊销的令牌、停用的账号、改过的设置都回到了备份那时的样子，要的话重新改一遍",
		}
	}
	return nil
}

func takenText(taken backup.Taken) string {
	var b strings.Builder
	fmt.Fprintf(&b, "备份好了：%s\n", taken.Dir)
	writeManifest(&b, taken.Manifest)
	for _, warning := range taken.Warnings {
		fmt.Fprintf(&b, "⚠ %s\n", warning)
	}
	return b.String()
}

func verifiedText(verified backup.Verified) string {
	var b strings.Builder
	fmt.Fprintf(&b, "备份完好：%s\n", verified.Dir)
	writeManifest(&b, verified.Manifest)
	if verified.Newer != "" {
		fmt.Fprintf(&b, "⚠ 这版程序还原不了它：%s\n", verified.Newer)
	}
	return b.String()
}

func restoredText(restored backup.Restored) string {
	var b strings.Builder
	fmt.Fprintf(&b, "还原好了：%s\n", restored.DatabasePath)
	writeManifest(&b, restored.Manifest)
	if restored.UndidUnfinished {
		b.WriteString("  上次有一次还原换到一半，这次先退回了原样，再重新还原\n")
	}
	if restored.PreviousDir != "" {
		fmt.Fprintf(&b, "  原来的库挪到了 %s，没有删；确认没问题后可以删掉。\n  要换回去：停掉主控，把数据目录里现在的库文件挪走，再把那里的库文件挪回来\n", restored.PreviousDir)
	}
	if restored.UnfinishedPlans > 0 {
		fmt.Fprintf(&b, "⚠ 备份那时有 %d 份方案批准了还没结束。主控起来后接着看它们：离期限太久的不会自动改回或重新下发，标成待核实，要去集群里看一眼改动现在好不好\n", restored.UnfinishedPlans)
	}
	return b.String()
}

func writeManifest(b *strings.Builder, m backup.Manifest) {
	fmt.Fprintf(b, "  时刻  %s（内容都是这一刻的）\n", m.TakenAt)
	fmt.Fprintf(b, "  程序  %s\n", m.ProgramVersion)
	for _, file := range m.Files {
		fmt.Fprintf(b, "  文件  %s  %s  表结构版本 %d\n", file.Name, backup.FormatBytes(file.SizeBytes), file.SchemaVersion)
	}
}
