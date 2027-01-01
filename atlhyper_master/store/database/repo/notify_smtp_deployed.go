// atlhyper_master_v2/database/repo/notify_smtp_deployed.go
// NotifySMTPRepository 的另一种实现：发件设置由部署配置给（MASTER_SMTP_*）
package repo

import (
	"context"

	"AtlHyper/atlhyper_master/store/database"
)

// WithDeployedNotifySMTP 发件设置由部署配置给，用它、不用库里存的；nil = 没给，照旧用库里的
func WithDeployedNotifySMTP(settings *database.NotifySMTP) Option {
	return func(o *options) { o.smtp = settings }
}

// deployedNotifySMTP 谁读都是部署配置给的那一份，也改不了。库里那一行不读、不动：去掉部署配置就又用它
type deployedNotifySMTP struct{ settings database.NotifySMTP }

func (d deployedNotifySMTP) Get(context.Context) (*database.NotifySMTP, error) {
	settings := d.settings
	settings.Deployed = true
	return &settings, nil
}

func (deployedNotifySMTP) Save(context.Context, *database.NotifySMTP) error {
	return database.ErrNotifySMTPDeployed
}

var _ database.NotifySMTPRepository = deployedNotifySMTP{}
