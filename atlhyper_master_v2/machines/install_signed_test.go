package machines

import (
	"bytes"
	"crypto/ed25519"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"AtlHyper/common/agentrelease"
	"AtlHyper/common/buildinfo"
	"AtlHyper/model_v3/machine"
)

// withScript 主控带着 v2（amd64），旁边放着安装脚本的说明；describe 说的是哪一份、什么时候的、用哪把钥匙签（nil = 不签）
func withScript(t *testing.T, describe func(p *programStore, key ed25519.PrivateKey) (script []byte, built int64, signer ed25519.PrivateKey)) *programStore {
	t.Helper()
	private, public, err := agentrelease.NewKey()
	if err != nil {
		t.Fatal(err)
	}
	key, err := agentrelease.ParsePrivateKey(private)
	if err != nil {
		t.Fatal(err)
	}
	p := newProgramStoreWith(t.TempDir(), func() agentrelease.Keys {
		keys, _ := agentrelease.ParseKeys("test " + public)
		return keys
	})
	if err := os.WriteFile(p.Path(onAMD64), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	script, built, signer := describe(p, key)
	if script == nil {
		return p
	}
	about := agentrelease.DescribeScript("v2", time.Unix(built, 0), script)
	if signer != nil {
		if about, err = about.SignedWith(signer); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(p.scriptReleasePath(), about.Encode(), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

func composed(p *programStore) []byte { return installScript(buildinfo.Version(), "", p.sums()) }

func signedScript(t *testing.T) *programStore {
	return withScript(t, func(p *programStore, key ed25519.PrivateKey) ([]byte, int64, ed25519.PrivateKey) {
		return composed(p), carriedBuilt, key
	})
}

// 说明与这个主控给的脚本对得上、签名认得，才连着说明一起给；别的照旧只给脚本
func TestInstallScript_Release(t *testing.T) {
	_, stranger, _ := ed25519.GenerateKey(nil)
	p := signedScript(t)
	got := p.script()
	about, err := agentrelease.ParseScript(got.release)
	if err != nil || !about.Describes(got.content) || !got.built.Equal(time.Unix(carriedBuilt, 0)) || !bytes.Contains(got.content, []byte("\nAGENT_SHA256_amd64="+p.sums()[onAMD64]+"\n")) {
		t.Fatalf("签过的：%v %+v", err, about)
	}
	for name, p := range map[string]*programStore{
		"没有说明": withScript(t, func(*programStore, ed25519.PrivateKey) ([]byte, int64, ed25519.PrivateKey) { return nil, 0, nil }),
		"没有签名": withScript(t, func(p *programStore, _ ed25519.PrivateKey) ([]byte, int64, ed25519.PrivateKey) {
			return composed(p), carriedBuilt, nil
		}),
		"别人签的": withScript(t, func(p *programStore, _ ed25519.PrivateKey) ([]byte, int64, ed25519.PrivateKey) {
			return composed(p), carriedBuilt, stranger
		}),
		"说的是另一份": withScript(t, func(p *programStore, key ed25519.PrivateKey) ([]byte, int64, ed25519.PrivateKey) {
			return append(composed(p), '#'), carriedBuilt, key
		}),
	} {
		if got := p.script(); got.release != nil || !bytes.Equal(got.content, composed(p)) {
			t.Errorf("%s：%q", name, got.release)
		}
	}
}

// 给哪一条：程序说自己有这个本事、主控的脚本签过、不比装着的旧，三样都有才给短的
func TestRerunCommand(t *testing.T) {
	signed := signedScript(t)
	knows := signed.script().signer
	checks := func(change func(*Installed)) *Installed {
		in := &Installed{Revision: "ab", Program: "v1", Arch: "amd64", Built: carriedBuilt - 60, ScriptKeys: []string{"0000000000000000", knows}}
		change(in)
		return in
	}
	same := func(*Installed) {}
	for name, tc := range map[string]struct {
		in     *Installed
		signed bool
		want   string
	}{
		"比脚本旧":          {checks(same), true, machine.RerunCommand},
		"与脚本同一版":        {checks(func(in *Installed) { in.Built = carriedBuilt }), true, machine.RerunCommand},
		"比脚本新：主控退回过":    {checks(func(in *Installed) { in.Built = carriedBuilt + 1 }), true, ""},
		"说不出自己是什么时候的":   {checks(func(in *Installed) { in.Built = 0 }), true, ""},
		"程序还没有这个本事":     {checks(func(in *Installed) { in.ScriptKeys = nil }), true, ""},
		"换了钥匙，它不认得新的那把": {checks(func(in *Installed) { in.ScriptKeys = []string{"0000000000000000"} }), true, ""},
		"主控的脚本没有签名":     {checks(same), false, ""},
		"早先的装法，或没有装过":   {nil, true, ""},
		"Mac 用的是同一份脚本":  {checks(func(in *Installed) { in.System, in.Arch = onMac.OS, onMac.Arch }), true, machine.RerunCommand},
	} {
		s := &Service{programs: carrying(t, true), now: time.Now}
		if tc.signed {
			s.programs = signed
		}
		if got := s.RerunCommand(Machine{Installed: tc.in}); got != tc.want {
			t.Errorf("%s：%q", name, got)
		}
	}
}

// 机器说自己认得哪几把钥匙签的脚本，主控读得出；没有说的、乱写的不算
func TestParseInstalled_ScriptKeys(t *testing.T) {
	report := machine.Report{Revision: "ab", Program: "v1", ScriptKeys: []string{"0123456789abcdef", "fedcba9876543210"}}
	if in, err := parseInstalled(report.Encode(), Collect{}, time.Now()); err != nil || !slices.Equal(in.ScriptKeys, report.ScriptKeys) {
		t.Errorf("%v %+v", err, in)
	}
	for _, text := range []string{machine.Report{Revision: "ab", Program: "v1"}.Encode(), "revision=ab\nscript_keys=\n", "revision=ab\nscript_keys=yes,0123456789ABCDEF,<b>\n", "revision=ab\nscript_keys=" + strings.Repeat("0123456789abcdef,", 100) + "\n"} {
		if in, err := parseInstalled(text, Collect{}, time.Now()); err != nil || len(in.ScriptKeys) > 0 {
			t.Errorf("%q：%v %+v", text, err, in)
		}
	}
}
