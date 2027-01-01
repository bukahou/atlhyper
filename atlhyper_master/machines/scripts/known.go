package scripts

import "regexp"

// builtinTimers 系统与常见软件包自带的定时器：不是客户自己加的，页面上收起来。失败了照样说；没按时跑的不判，
// 它们很多会随机往后挪几个小时、或攒到开机才跑。node-exporter 不说单元文件在哪个目录，所以只能认名字
var builtinTimers = regexp.MustCompile(`^(` +
	// systemd 自己的
	`systemd-.+|user-runtime-dir@.+|` +
	// Debian、Ubuntu
	`apt-daily|apt-daily-upgrade|dpkg-db-backup|motd-news|update-notifier-.+|apport-autoreport|ua-timer|ubuntu-advantage-.+|esm-cache|` +
	`snapd\..+|e2scrub_all|man-db|exim4-base|phpsessionclean|popularity-contest|launchpadlib-cache-clean|ntpsec-rotate-stats|` +
	// RHEL、Fedora、SUSE、Arch
	`dnf-.+|dnf5-.+|dnf-system-upgrade-cleanup|unbound-anchor|pcp-.+|insights-client.*|rhsmcertd.*|rhc-.+|packagekit-.+|selinux-check-proper-disable|` +
	`backup-rpmdb|backup-sysconfig|check-battery|issue-generator|transactional-update|snapper-.+|rebootmgr|archlinux-keyring-wkd-sync|shadow|pamac-.+|` +
	// 各家都有的
	`logrotate|fstrim|anacron|raid-check|mdcheck_(start|continue)|mdmonitor-oneshot|mdadm-last-resort@.+|mlocate-updatedb|plocate-updatedb|updatedb|locate|` +
	`sysstat-(collect|summary|rotate)|fwupd-refresh|btrfs-.+|xfs_scrub_all.*|zfs-.+|grub-boot-success|atop-rotate|chrony-.+|smartd-.+|google-.+|amazon-.+|azure-.+|walinuxagent-.+` +
	`)$`)

// IsBuiltin 这个定时器是不是系统自带的
func IsBuiltin(timer string) bool { return builtinTimers.MatchString(timer) }
