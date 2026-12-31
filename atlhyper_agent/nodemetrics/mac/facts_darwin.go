package mac

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net"
	"os/exec"
	"strings"
	"time"

	"golang.org/x/sys/unix"
)

const toolTimeout = 8 * time.Second

type system struct{}

func (system) Layout() (Layout, error) {
	physical, err := plistAsJSON("/usr/sbin/diskutil", "list", "-plist", "physical")
	if err != nil {
		return Layout{}, err
	}
	all, err := plistAsJSON("/usr/sbin/diskutil", "list", "-plist")
	if err != nil {
		return Layout{}, err
	}
	return parseLayout(physical, all)
}

func plistAsJSON(command string, args ...string) ([]byte, error) {
	list, err := output(nil, command, args...)
	if err != nil {
		return nil, err
	}
	return output(list, "/usr/bin/plutil", "-convert", "json", "-o", "-", "-")
}

func output(input []byte, command string, args ...string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(context.Background(), toolTimeout)
	defer cancel()
	run := exec.CommandContext(ctx, command, args...)
	var said bytes.Buffer
	run.Stdin, run.Stderr = bytes.NewReader(input), &said
	out, err := run.Output()
	if err != nil {
		return nil, fmt.Errorf("%s：%w：%s", command, err, bytes.TrimSpace(said.Bytes()))
	}
	return out, nil
}

func (system) NICs() map[string]NIC {
	out := map[string]NIC{}
	list, err := net.Interfaces()
	if err != nil {
		log.Warn("没有读到有哪几块网卡", "err", err)
		return out
	}
	for _, one := range list {
		if !physicalNIC.MatchString(one.Name) {
			continue
		}
		message, _ := unix.SysctlRaw("net", unix.AF_ROUTE, 0, 0, unix.NET_RT_IFLIST2, one.Index) // 读不到时说不出多快
		out[one.Name] = NIC{Up: hasAddress(one), MTU: one.MTU, Speed: speedIn(message)}
	}
	return out
}

// hasAddress 没有插线、没有连上的网卡也写着 UP、RUNNING，地址却只有连上了才有
func hasAddress(one net.Interface) bool {
	addresses, err := one.Addrs()
	return err == nil && len(addresses) > 0
}

// Model 是哪一款，给人看的：Mac mini（Mac16,10），Apple M4。⛔ 只取这几样：同一份里还有序列号
func Model() string {
	var said struct {
		Hardware []struct {
			Name  string `json:"machine_name"`
			Model string `json:"machine_model"`
			Chip  string `json:"chip_type"`
		} `json:"SPHardwareDataType"`
	}
	if content, err := output(nil, "/usr/sbin/system_profiler", "-json", "SPHardwareDataType"); err == nil && json.Unmarshal(content, &said) == nil && len(said.Hardware) > 0 {
		if model := modelText(said.Hardware[0].Name, said.Hardware[0].Model, said.Hardware[0].Chip); model != "" {
			return model
		}
	}
	model, _ := unix.Sysctl("hw.model")
	chip, _ := unix.Sysctl("machdep.cpu.brand_string")
	return modelText("", strings.TrimSpace(model), strings.TrimSpace(chip))
}
