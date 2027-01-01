package scrub

import "regexp"

// rule 一条规则：认什么形状、换哪一段（group = 0 换整段，> 0 只换那个捕获组）
type rule struct {
	kind    Kind
	pattern *regexp.Regexp
	group   int
}

// 值里不出现的字符：空白、引号、尖括号（占位本身带尖括号，换过的不会再被认出）、反斜杠（JSON 转义）
const valueChars = `[^\s"'<>\\`

// rules 规则表（只此一处），按顺序执行：同一段先被前面的规则换掉，后面的就认不出它了（一处只算一次）
var rules = []rule{
	// PEM 私钥块：整块换掉（BEGIN 到 END；块里的换行可能已转义成 \n）
	{KindPrivateKey, regexp.MustCompile(`-----BEGIN (?:[A-Z0-9]+ )*PRIVATE KEY-----[\s\S]*?-----END (?:[A-Z0-9]+ )*PRIVATE KEY-----`), 0},
	// 截断了的私钥（只有 BEGIN，后面是 base64）：BEGIN 起到 base64 结束整段换掉
	{KindPrivateKey, regexp.MustCompile(`-----BEGIN (?:[A-Z0-9]+ )*PRIVATE KEY-----(?:[A-Za-z0-9+/=\s]|\\[nr])*`), 0},

	// Authorization 头（含 JSON 键值写法、Proxy-Authorization）：只换方案后面的凭据
	{KindAuthHeader, regexp.MustCompile(`(?i)authorization["']?\s*[:=]\s*["']?(?:bearer|basic|token|digest)\s+(` + valueChars + `,;]+)`), 1},

	// 带账号密码的地址：scheme://user:password@host —— 只换密码段，主机名照留
	{KindURLUserinfo, regexp.MustCompile(`\b[A-Za-z][A-Za-z0-9+.\-]*://[^\s:/?#@"'<>\\]+:(` + valueChars + `/?#@]+)@`), 1},

	// Go MySQL 的 DSN：user:password@tcp(…) / @unix(…)
	{KindDSNPassword, regexp.MustCompile(`\b[A-Za-z0-9_.\-]+:(` + valueChars + `/@:]+)@(?:tcp|tcp6|unix|udp)\(`), 1},
	// 键值式连接串（libpq）：同一串里有 host= 才算连接串（⛔ 单独的 password=… 不认）
	{KindDSNPassword, regexp.MustCompile(`(?i)\bhost=` + valueChars + `]+(?:\s+[a-z_]+=` + valueChars + `]+)*?\s+password=(` + valueChars + `]+)`), 1},
	{KindDSNPassword, regexp.MustCompile(`(?i)\bpassword=(` + valueChars + `]+)(?:\s+[a-z_]+=` + valueChars + `]+)*?\s+host=`), 1},
	// 分号分隔的连接串（ADO.NET / ODBC / JDBC）：同一串里有 Server / Data Source / Host 才算
	{KindDSNPassword, regexp.MustCompile(`(?i)\b(?:server|data source|host)\s*=[^;"'<>\\]+;(?:[^;"'<>\\]*;)*?\s*(?:password|pwd)\s*=\s*([^;"'<>\\\s]+)`), 1},

	// JWT：三段 base64url，前两段（头、声明）都是以 {" 开头的 JSON
	{KindJWT, regexp.MustCompile(`\beyJ[A-Za-z0-9_\-]{5,}\.eyJ[A-Za-z0-9_\-]{5,}\.[A-Za-z0-9_\-]*`), 0},

	// 厂商公开文档写明的令牌开头
	{KindVendorToken, regexp.MustCompile(`\b(?:AKIA|ASIA)[A-Z0-9]{16}\b`), 0},  // AWS 访问密钥 ID
	{KindVendorToken, regexp.MustCompile(`\bgh[pousr]_[A-Za-z0-9]{36,}`), 0},   // GitHub
	{KindVendorToken, regexp.MustCompile(`\bgithub_pat_[A-Za-z0-9_]{50,}`), 0}, // GitHub 细粒度令牌
	{KindVendorToken, regexp.MustCompile(`\bxox[abpr]-[A-Za-z0-9\-]{10,}`), 0}, // Slack
	{KindVendorToken, regexp.MustCompile(`\bsk-ant-[A-Za-z0-9_\-]{20,}`), 0},   // Anthropic
	{KindVendorToken, regexp.MustCompile(`\batl[kp]_[A-Za-z0-9_\-]{40,}`), 0},  // 本系统的集群令牌与访问令牌
}
