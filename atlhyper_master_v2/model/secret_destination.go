package model

import (
	"net/url"
	"strconv"
	"strings"
)

// SecretDestination 一份存着的密钥（模型 API Key、发件密码）会发往哪里。
//
// 规则只有一条，都在这里：去处变了，存着的那份不跟着过去，必须重新填（ProblemSecretAgain）；
// 只改了别的（路径、名称、账号、备注）不用。新加一种「地址 + 密钥」的设置时，给它写一个构造函数、保存之前比一次
type SecretDestination struct {
	vendor, scheme, host, port string
}

// SameAs 是不是同一个去处
func (d SecretDestination) SameAs(o SecretDestination) bool { return d == o }

// APIDestination 一家厂商的接口地址；没写地址 = 这家的默认地址，与写了地址的算两处。读不懂的地址不等于任何一处
func APIDestination(vendor, baseURL string) SecretDestination {
	baseURL = strings.TrimSpace(baseURL)
	if baseURL == "" {
		return SecretDestination{vendor: vendor}
	}
	u, err := url.Parse(baseURL)
	if err != nil || u.Host == "" {
		return SecretDestination{vendor: vendor, scheme: "?", host: baseURL}
	}
	scheme, port := strings.ToLower(u.Scheme), u.Port()
	if port == "" {
		port = map[string]string{"http": "80", "https": "443"}[scheme]
	}
	return SecretDestination{vendor: vendor, scheme: scheme, host: hostOf(u.Hostname()), port: port}
}

// identityAPIs 可以不填密钥、用集群身份换短期令牌的厂商 → 它的官方地址。那张令牌也是一把密钥，去处只能是官方地址
var identityAPIs = map[string]string{"anthropic": "https://api.anthropic.com"}

// UsesClusterIdentity 这家不填密钥时用集群身份
func UsesClusterIdentity(vendor string) bool { return identityAPIs[vendor] != "" }

// KeylessAddressAllowed 没有密钥时能不能用这个地址：用集群身份的厂商只能是官方地址（不写地址就是它）；
// 别的厂商（自己部署的服务）没有密钥就什么都不带，地址随便填
func KeylessAddressAllowed(vendor, baseURL string) bool {
	official := identityAPIs[vendor]
	to := APIDestination(vendor, baseURL)
	return official == "" || to.SameAs(APIDestination(vendor, "")) || to.SameAs(APIDestination(vendor, official))
}

// MailDestination 一台发件服务器；加不加密算不同的去处
func MailDestination(host string, port int, tls bool) SecretDestination {
	scheme := "smtp"
	if tls {
		scheme = "smtps"
	}
	return SecretDestination{scheme: scheme, host: hostOf(strings.TrimSpace(host)), port: strconv.Itoa(port)}
}

// hostOf 主机名不分大小写，末尾带不带点是同一台
func hostOf(host string) string { return strings.TrimSuffix(strings.ToLower(host), ".") }
