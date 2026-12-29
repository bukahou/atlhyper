package accountmail

var chinese = copyText{
	site:   "AtlHyper（{url}）",
	noSite: "AtlHyper ",
	subject: map[Kind]string{
		FirstPassword:  "AtlHyper：设第一个密码的验证码",
		ForgotPassword: "AtlHyper：重新设密码的验证码",
		ChangePassword: "AtlHyper：改密码的验证码",
		AddEmail:       "AtlHyper：确认邮箱的验证码",
	},
	why: map[Kind]string{
		FirstPassword:  "你在 {site}的成员名单里，还没设过密码。用下面的验证码设第一个。",
		ForgotPassword: "有人在 {site}点了「忘了密码」，填的是这个邮箱。",
		ChangePassword: "你正在 {site}改自己的密码。",
		AddEmail:       "有人正在 {site}把这个邮箱加到自己的账号上。",
	},
	code:  "验证码：{code}",
	valid: "{minutes} 分钟内有效，只能用一次。",
	next: map[Kind]string{
		FirstPassword:  "回到刚才那一页，填上它和新密码，就登录进去了。",
		ForgotPassword: "回到刚才那一页，填上它和新密码，就登录进去了；以前的登录会全部退出。",
		ChangePassword: "回到刚才那一页填上。改好之后所有地方都会退出，要用新密码重新登录。",
		AddEmail:       "回到刚才那一页填上。",
	},
	ignore: map[Kind]string{
		FirstPassword:  "不是你本人要的，不用理这封信，密码不会被设上。不要把验证码告诉任何人。",
		ForgotPassword: "不是你本人要的，不用理这封信，密码不会变。不要把验证码告诉任何人。",
		ChangePassword: "不是你本人在改，说明有人登录着你的账号：不要把验证码告诉任何人，到「我的账号」退出别处的登录，再改一次密码。",
		AddEmail:       "不是你本人要的，不用理这封信，邮箱不会被加上。不要把验证码告诉任何人。",
	},
	changedSubject: "AtlHyper：你的邮箱被改了",
	changed:        "{site}的管理员把你账号上的邮箱换成了另一个。以前的登录都已经退出，原来的登录方式不能再用，要用新邮箱重新注册一次；账号和等级都还在。",
	resetSubject:   "AtlHyper：请重新注册一次",
	reset:          "{site}的管理员让你重新注册一次。以前的登录都已经退出，原来的登录方式不能再用；还是用这个邮箱来注册，账号和等级都还在。",
	ask:            "你不知道这件事的话，去问管理员。",
}
