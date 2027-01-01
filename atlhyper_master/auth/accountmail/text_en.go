package accountmail

var english = copyText{
	site:   "AtlHyper ({url})",
	noSite: "AtlHyper",
	subject: map[Kind]string{
		FirstPassword:  "AtlHyper: code to set your password",
		ForgotPassword: "AtlHyper: code to reset your password",
		ChangePassword: "AtlHyper: code to change your password",
		AddEmail:       "AtlHyper: code to confirm your email",
	},
	why: map[Kind]string{
		FirstPassword:  "You are on the member list of {site} and have not set a password yet. Use this code to set your first one.",
		ForgotPassword: "Someone chose “Forgot password” on {site} and entered this email address.",
		ChangePassword: "You are changing your password on {site}.",
		AddEmail:       "Someone is adding this email address to their account on {site}.",
	},
	code:  "Code: {code}",
	valid: "It works once, within {minutes} minutes. ",
	next: map[Kind]string{
		FirstPassword:  "Enter it with your new password on the page you came from, and you are signed in.",
		ForgotPassword: "Enter it with your new password on the page you came from, and you are signed in; every earlier sign-in ends.",
		ChangePassword: "Enter it on the page you came from. After the change you are signed out everywhere and sign in again with the new password.",
		AddEmail:       "Enter it on the page you came from.",
	},
	ignore: map[Kind]string{
		FirstPassword:  "If this wasn’t you, ignore this email: no password will be set. Don’t share the code with anyone.",
		ForgotPassword: "If this wasn’t you, ignore this email: your password stays the same. Don’t share the code with anyone.",
		ChangePassword: "If this wasn’t you, someone is signed in to your account: don’t share the code, sign out other devices under “My account”, and change your password.",
		AddEmail:       "If this wasn’t you, ignore this email: the address will not be added. Don’t share the code with anyone.",
	},
	changedSubject: "AtlHyper: your email address was changed",
	changed:        "An administrator of {site} replaced the email address on your account. You have been signed out everywhere and your old way of signing in no longer works. Register again with the new email address; your account and access level are kept.",
	resetSubject:   "AtlHyper: please register again",
	reset:          "An administrator of {site} asked you to register again. You have been signed out everywhere and your old way of signing in no longer works. Register with this same email address; your account and access level are kept.",
	ask:            "If you don’t know about this, ask your administrator.",
}
