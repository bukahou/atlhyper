package mac

import (
	"encoding/binary"
	"os/exec"
	"strings"
	"testing"
	"unsafe"

	"golang.org/x/sys/unix"
)

// 问系统的那几样真的问得到：盘怎么摆的、是哪一款、在用的网卡
func TestMac_Facts(t *testing.T) {
	layout, err := system{}.Layout()
	if err != nil || !layout.Physical["disk0"] || len(layout.Stores) == 0 {
		t.Errorf("盘 %+v %v", layout, err)
	}
	t.Logf("真的盘 %v，容器在哪 %v", layout.Physical, layout.Stores)
	model, chip := Model(), command(t, "sysctl", "-n", "machdep.cpu.brand_string")
	if !strings.Contains(model, command(t, "sysctl", "-n", "hw.model")) || !strings.HasSuffix(model, chip) {
		t.Errorf("是哪一款：%q；系统说芯片是 %q", model, chip)
	}
	t.Logf("是哪一款：%s", model)
	nics := system{}.NICs()
	inUse := strings.TrimSpace(strings.TrimPrefix(command(t, "sh", "-c", "route -n get default | grep interface:"), "interface:"))
	if nic := nics[inUse]; !nic.Up || nic.MTU == 0 {
		t.Errorf("默认的那一条路走 %s，这里说它 %+v", inUse, nic)
	}
	t.Logf("在用的是 %s，全部 %+v\n%s", inUse, nics, command(t, "ifconfig", inUse))
}

func command(t *testing.T, name string, args ...string) string {
	t.Helper()
	out, err := exec.CommandContext(t.Context(), name, args...).Output()
	if err != nil {
		t.Fatalf("%s %v：%v", name, args, err)
	}
	return strings.TrimSpace(string(out))
}

// speedIn 从那个位置取，与系统的结构一致
func TestMac_SpeedOffset(t *testing.T) {
	at := unsafe.Offsetof(unix.IfMsghdr2{}.Data) + unsafe.Offsetof(unix.IfData64{}.Baudrate)
	message := make([]byte, at+8)
	binary.LittleEndian.PutUint64(message[at:], 1e9)
	if got := speedIn(message); got != 1e9 {
		t.Errorf("系统写在第 %d 个字节，取到 %d", at, got)
	}
}
