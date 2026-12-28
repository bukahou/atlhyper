package account

import (
	"net/http"
	"time"

	"github.com/bukahou/akasha/pkg/idp/localaccount"
)

// DeviceCookieName 「登录过的设备」的凭据放在这个 Cookie 里：有了它，知道登录名的人连着输错，锁不住本人登录过的浏览器。
// 它不能代替密码；⛔ 与设定码同级，不进日志与审计。退出登录时不删：删了，下次登录又成了新设备。
// 带 __Host- 前缀的 Cookie 浏览器只收本域名自己经 https（或本机）设的，别的子域名盖不掉它
const DeviceCookieName = "__Host-atlhyper_device"

func heldDevice(r *http.Request) localaccount.DeviceCredentials {
	c, err := r.Cookie(DeviceCookieName)
	if err != nil || len(c.Value) > localaccount.MaxDeviceCredentialsBytes {
		return ""
	}
	return localaccount.DeviceCredentials(c.Value)
}

// storeDevice 存下新的整段凭据；没给时不动原来的
func storeDevice(w http.ResponseWriter, held localaccount.DeviceCredentials) {
	if held == "" {
		return
	}
	http.SetCookie(w, &http.Cookie{
		Name: DeviceCookieName, Value: string(held), Path: "/", MaxAge: int(localaccount.DeviceCredentialsMaxAge / time.Second),
		HttpOnly: true, Secure: true, SameSite: http.SameSiteLaxMode,
	})
}
