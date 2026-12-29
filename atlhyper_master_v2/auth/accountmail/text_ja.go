package accountmail

var japanese = copyText{
	site:   "AtlHyper（{url}）",
	noSite: "AtlHyper ",
	subject: map[Kind]string{
		FirstPassword:  "AtlHyper：パスワード設定用の確認コード",
		ForgotPassword: "AtlHyper：パスワード再設定用の確認コード",
		ChangePassword: "AtlHyper：パスワード変更用の確認コード",
		AddEmail:       "AtlHyper：メールアドレス確認用のコード",
	},
	why: map[Kind]string{
		FirstPassword:  "{site}のメンバーに登録されていますが、パスワードはまだ設定されていません。下の確認コードで最初のパスワードを設定してください。",
		ForgotPassword: "{site}で「パスワードを忘れた」の操作があり、このメールアドレスが入力されました。",
		ChangePassword: "{site}でご自分のパスワードを変更しようとしています。",
		AddEmail:       "{site}で、このメールアドレスをアカウントに追加しようとしている人がいます。",
	},
	code:  "確認コード：{code}",
	valid: "{minutes} 分間有効で、使えるのは 1 回だけです。",
	next: map[Kind]string{
		FirstPassword:  "元の画面でこのコードと新しいパスワードを入力すると、そのままログインできます。",
		ForgotPassword: "元の画面でこのコードと新しいパスワードを入力すると、そのままログインできます。これまでのログインはすべて終了します。",
		ChangePassword: "元の画面で入力してください。変更するとすべての端末からログアウトするので、新しいパスワードでログインし直してください。",
		AddEmail:       "元の画面で入力してください。",
	},
	ignore: map[Kind]string{
		FirstPassword:  "心当たりがない場合は、このメールを無視してください。パスワードは設定されません。確認コードは誰にも教えないでください。",
		ForgotPassword: "心当たりがない場合は、このメールを無視してください。パスワードは変わりません。確認コードは誰にも教えないでください。",
		ChangePassword: "心当たりがない場合は、誰かがあなたのアカウントにログインしています。確認コードは誰にも教えず、「マイアカウント」でほかの端末のログインを終了してから、パスワードを変更し直してください。",
		AddEmail:       "心当たりがない場合は、このメールを無視してください。メールアドレスは追加されません。確認コードは誰にも教えないでください。",
	},
	changedSubject: "AtlHyper：メールアドレスが変更されました",
	changed:        "{site}の管理者が、あなたのアカウントのメールアドレスを別のものに変更しました。これまでのログインはすべて終了し、以前のログイン方法は使えません。新しいメールアドレスで登録し直してください。アカウントとレベルはそのまま残っています。",
	resetSubject:   "AtlHyper：登録のやり直しのお願い",
	reset:          "{site}の管理者が、登録のやり直しを求めています。これまでのログインはすべて終了し、以前のログイン方法は使えません。同じメールアドレスで登録し直してください。アカウントとレベルはそのまま残っています。",
	ask:            "心当たりがない場合は、管理者に確認してください。",
}
