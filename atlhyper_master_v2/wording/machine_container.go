package wording

// MachineContainerCopy 外面的机器上的容器停了、没有再起来时的说法；页面用同样的几段
type MachineContainerCopy struct {
	Stopped   string // {machine} {container}
	StoppedAt string // {at}
	Ran       string // {time} 停下来之前一直开了多久
	Again     string // 又跑起来了
	Quiet     string // 有人让它不提醒
	Gone      string // 机器上没有它了
}

var zhMachineContainer = MachineContainerCopy{
	Stopped:   "机器 {machine} 的容器 {container} 停了，没有再起来",
	StoppedAt: "{at} 停的",
	Ran:       "停之前一直开了 {time}",
	Again:     "又跑起来了",
	Quiet:     "有人设了不再提醒这个容器",
	Gone:      "机器上已经没有这个容器了",
}

var jaMachineContainer = MachineContainerCopy{
	Stopped:   "マシン {machine} のコンテナ {container} が停止し、起動していません",
	StoppedAt: "停止は {at}",
	Ran:       "それまで {time}稼働していました",
	Again:     "再び起動しました",
	Quiet:     "このコンテナは通知しない設定になりました",
	Gone:      "このコンテナはマシンからなくなりました",
}

var enMachineContainer = MachineContainerCopy{
	Stopped:   "Container {container} on machine {machine} stopped and did not come back",
	StoppedAt: "it stopped at {at}",
	Ran:       "it had been running for {time}",
	Again:     "it is running again",
	Quiet:     "someone turned off the alerts for this container",
	Gone:      "the container is no longer on the machine",
}
