package accountmail

import (
	"strings"
	"time"

	"AtlHyper/atlhyper_master/notify/notifier/channel"
	"AtlHyper/atlhyper_master/shared/wording"
)

// copyText 一种语言的几句话。{site} 是哪一个 AtlHyper，{code} 码，{minutes} 码管几分钟
type copyText struct {
	// site 怎么说是哪一个 AtlHyper（{url} 是它的地址）；noSite 不知道地址时。用得着空格的语言，空格写在这两个里，后面直接接着写
	site, noSite string
	// subject、why 每种验证码信的标题与第一句
	subject, why map[Kind]string
	code         string
	valid        string
	// next 拿到码之后做什么
	next map[Kind]string
	// ignore 不是本人要的怎么办
	ignore map[Kind]string
	// changed 邮箱被管理员改了，reset 管理员让他用原来的邮箱重新注册；ask 不知道这件事的怎么办
	changedSubject, changed, resetSubject, reset, ask string
}

func textOf(language wording.Language) copyText {
	switch language {
	case wording.Japanese:
		return japanese
	case wording.English:
		return english
	}
	return chinese
}

// siteName 信里怎么说是哪一个 AtlHyper；⛔ 只用配置里的地址，不取请求头（那是要码的人随便写的）
func (m *Mailer) siteName(t copyText) string {
	if m.site == "" {
		return t.noSite
	}
	return wording.Fill(t.site, "url", strings.TrimSuffix(m.site, "/"))
}

func (m *Mailer) codeLetter(l letter, code string, validFor time.Duration) *channel.Message {
	t := textOf(l.language)
	body := strings.Join([]string{t.why[l.kind], t.code, t.valid + t.next[l.kind], t.ignore[l.kind]}, "\n\n")
	return &channel.Message{Subject: t.subject[l.kind], Language: string(l.language), Format: "text",
		Body: wording.Fill(body, "site", m.siteName(t), "code", code, "minutes", int(validFor.Minutes()))}
}

// changedLetter 不知道收信的人用哪种语言，三种写在一封里
func (m *Mailer) changedLetter(sameAddress bool) *channel.Message {
	var subjects, bodies []string
	for _, language := range wording.Languages() {
		t := textOf(language)
		subject, what := t.changedSubject, t.changed
		if sameAddress {
			subject, what = t.resetSubject, t.reset
		}
		subjects = append(subjects, subject)
		bodies = append(bodies, wording.Fill(what+"\n\n"+t.ask, "site", m.siteName(t)))
	}
	return &channel.Message{Subject: strings.Join(subjects, " / "), Format: "text", Body: strings.Join(bodies, "\n\n————\n\n")}
}
