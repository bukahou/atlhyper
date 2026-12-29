// Package machine 不在 K8s 里的机器：名字的规矩，与它的指标在库里用的主机标识。Master 与 Station 共用这一份。
package machine

import (
	"errors"
	"regexp"
	"strings"
)

// hostPrefix 主机标识的开头。K8s 的节点名里不能有斜杠，所以机器的标识不会与任何一台节点相同：
// 按节点名查的查不到它，拿着它的令牌自称是某台节点也混不进那台的数据
const hostPrefix = "machine/"

// HostID 一台机器的指标在库里的主机标识（与节点的 net.host.name 同一列）
func HostID(name string) string { return hostPrefix + name }

// NameOfHost 主机标识是一台机器的时给出它的名字；是集群里的节点时 ok 为假
func NameOfHost(hostID string) (name string, ok bool) { return strings.CutPrefix(hostID, hostPrefix) }

// maxNameLength 名字最长多少个字符，与 K8s 标签的值、主机名的一段相同
const maxNameLength = 63

var namePattern = regexp.MustCompile(`^[a-z0-9]([a-z0-9.-]*[a-z0-9])?$`)

// ErrInvalidName 名字不合规矩
var ErrInvalidName = errors.New("机器的名字只能有小写字母、数字、- 和 .，首尾是字母或数字，最长 63 个字符")

// ValidateName 核对名字；它会进网址、主体键与每条数据，所以与 K8s 的节点名同一种写法
func ValidateName(name string) error {
	if len(name) > maxNameLength || !namePattern.MatchString(name) {
		return ErrInvalidName
	}
	return nil
}
