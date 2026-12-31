package diskhealth

import (
	"errors"
	"fmt"
	"runtime"
	"unsafe"

	"golang.org/x/sys/unix"
)

// 盘睡没睡，照 ATA 的 CHECK POWER MODE 问，经 SCSI 的 ATA PASS-THROUGH(16) 带过去（T10 的 SAT 规范）。盘在睡时这一句由它的控制器答，不会转起来
const (
	ataPassThrough16  = 0x85
	ataNonData        = 3 << 1 // 不带数据的命令
	ataWantRegisters  = 0x20   // 把盘的寄存器放在 sense 里带回来：答案在里面
	ataCheckPowerMode = 0xe5

	sgIO             = 0x2285
	sgNoData         = -1
	sgTimeoutMS      = 20_000
	senseBytes       = 64
	senseFixed       = 0x70
	senseDescriptor  = 0x72
	senseRecovered   = 0x01
	senseRegisters   = 0x1d // ASCQ：这不是出错，是带回来的寄存器
	ataReturn        = 0x09
	ataStatusError   = 1 << 0
	checkCondition   = 0x02
	senseReturnBytes = 14
)

// sgHeader 内核的 struct sg_io_hdr
type sgHeader struct {
	interfaceID    int32
	direction      int32
	commandLen     uint8
	maxSenseLen    uint8
	vectors        uint16
	dataLen        uint32
	data           unsafe.Pointer
	command        unsafe.Pointer
	sense          unsafe.Pointer
	timeout        uint32
	flags          uint32
	packID         int32
	userData       unsafe.Pointer
	status         uint8
	maskedStatus   uint8
	messageStatus  uint8
	senseLen       uint8
	hostStatus     uint16
	driverStatus   uint16
	residual       int32
	duration, info uint32
}

func powerModeCommand() [16]byte {
	return [16]byte{0: ataPassThrough16, 1: ataNonData, 2: ataWantRegisters, 14: ataCheckPowerMode}
}

// askPowerMode 盘醒没醒着
func askPowerMode(path string) (awake bool, err error) {
	// 不加 O_NONBLOCK 的话，可以拆的盘会先被问一遍介质在不在
	fd, err := unix.Open(path, unix.O_RDONLY|unix.O_NONBLOCK|unix.O_CLOEXEC, 0)
	if err != nil {
		return false, err
	}
	defer unix.Close(fd)
	command, sense := new([16]byte), new([senseBytes]byte)
	*command = powerModeCommand()
	header := &sgHeader{interfaceID: 'S', direction: sgNoData, commandLen: uint8(len(command)), maxSenseLen: senseBytes,
		command: unsafe.Pointer(command), sense: unsafe.Pointer(sense), timeout: sgTimeoutMS}
	var pinned runtime.Pinner // 地址在结构体里交给内核
	pinned.Pin(command)
	pinned.Pin(sense)
	defer pinned.Unpin()
	if _, _, errno := unix.Syscall(unix.SYS_IOCTL, uintptr(fd), sgIO, uintptr(unsafe.Pointer(header))); errno != 0 {
		return false, errno
	}
	if header.status != checkCondition {
		return false, fmt.Errorf("没有带回寄存器（状态 %#x、主机 %#x、驱动 %#x）", header.status, header.hostStatus, header.driverStatus)
	}
	return awakeBy(sense[:min(int(header.senseLen), senseBytes)])
}

var errNoRegisters = errors.New("盘没有把寄存器带回来")

// awakeBy 从带回来的寄存器里看醒没醒着
func awakeBy(sense []byte) (bool, error) {
	if len(sense) < senseReturnBytes {
		return false, errNoRegisters
	}
	var status, mode byte
	switch sense[0] &^ 0x81 { // 最高位是「有效」，最低位是「说的是上一条命令」
	case senseDescriptor:
		if sense[1]&0x0f != senseRecovered || sense[2] != 0 || sense[3] != senseRegisters {
			return false, errNoRegisters
		}
		for at := 8; ; at += int(sense[at+1]) + 2 {
			if at+senseReturnBytes > len(sense) {
				return false, errNoRegisters
			}
			if sense[at] == ataReturn {
				mode, status = sense[at+5], sense[at+13]
				break
			}
		}
	case senseFixed:
		if sense[2]&0x0f != senseRecovered || sense[12] != 0 || sense[13] != senseRegisters {
			return false, errNoRegisters
		}
		mode, status = sense[6], sense[4]
	default:
		return false, errNoRegisters
	}
	if status&ataStatusError != 0 {
		return false, errors.New("盘不认得这一句")
	}
	switch mode { // ACS-4 表 205
	case 0x00, 0x01, 0x40: // 停转了；0x40 是靠闪存缓存顶着、盘片停着
		return false, nil
	case 0x41, 0x80, 0x81, 0x82, 0x83, 0xff:
		return true, nil
	default:
		return false, fmt.Errorf("不认得的电源状态 %#x", mode)
	}
}
