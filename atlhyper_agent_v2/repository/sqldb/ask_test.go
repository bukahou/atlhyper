package sqldb

import (
	"bufio"
	"bytes"
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha1"
	"crypto/x509"
	"encoding/binary"
	"encoding/hex"
	"encoding/pem"
	"net"
	"testing"

	"AtlHyper/model_v3/middleware"
)

const fakePassword = "not-a-real-password"

// RFC 7677 第 3 节的例子（那里的第一句带着用户名，PostgreSQL 的不带）
func TestScram_MatchesTheStandard(t *testing.T) {
	s := newScram("pencil", "rOprNGfwEbeRWgbNEkqO")
	const server = "r=rOprNGfwEbeRWgbNEkqO%hvYDpWUa2RaTCAfuxFIlj)hNlF$k0,s=W22ZaJ0SNY7soEsUEjb6gQ==,i=4096"
	got, err := s.finalFor("n=user,r=rOprNGfwEbeRWgbNEkqO", server)
	if want := "c=biws,r=rOprNGfwEbeRWgbNEkqO%hvYDpWUa2RaTCAfuxFIlj)hNlF$k0,p=dHzbZapWIk4jUhN+Ute9ytag9zjfMHgsqmmiz7AndVQ="; err != nil || got != want {
		t.Errorf("得到 %s（%v）", got, err)
	}
	if !s.verified("v=6rriTRBi23WpRR/wtup+mMhUZUn/dB5nLTJRsjl95G4=") || s.verified("v=AAAA") {
		t.Error("对方的证明认错了")
	}
	if _, err := s.final("r=someone-else,s=W22ZaJ0SNY7soEsUEjb6gQ==,i=4096"); err == nil {
		t.Error("随机数不是接着自己那一段的也认")
	}
}

// 与 MySQL 的 Go 驱动自己测试里的一组数对照
func TestProve_CachingSHA2(t *testing.T) {
	scramble := []byte{10, 47, 74, 111, 75, 73, 34, 48, 88, 76, 114, 74, 37, 13, 3, 80, 82, 2, 23, 21}
	if got := hex.EncodeToString(prove(cachingSHA2, "secret", scramble)); got != "f490e76f66d9d86665ce54d98c78d0acfe2fb0b08b423da807144873d30b312c" {
		t.Errorf("得到 %s", got)
	}
}

func listen(t *testing.T, serve func(net.Conn)) string {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	go func() {
		for conn, err := l.Accept(); err == nil; conn, err = l.Accept() {
			serve(conn)
			conn.Close()
		}
	}()
	return l.Addr().String()
}

func postgresMessage(kind byte, body string) []byte {
	return append(binary.BigEndian.AppendUint32([]byte{kind}, uint32(len(body)+4)), body...)
}

func postgresCells(cells ...string) string {
	out := binary.BigEndian.AppendUint16(nil, uint16(len(cells)))
	for _, c := range cells {
		if c == "NULL" {
			out = binary.BigEndian.AppendUint32(out, 0xffffffff)
			continue
		}
		out = append(binary.BigEndian.AppendUint32(out, uint32(len(c))), c...)
	}
	return string(out)
}

// fakePostgres 用最老的 md5 办法登录，密码对了答一行；refuse 不为空时登录就拒绝
func fakePostgres(refuse string, cells ...string) func(net.Conn) {
	return func(conn net.Conn) {
		p := &postgres{conn: conn, r: bufio.NewReader(conn)}
		var size [4]byte
		if _, err := p.r.Read(size[:]); err != nil {
			return
		}
		p.r.Discard(int(binary.BigEndian.Uint32(size[:])) - 4)
		if refuse != "" {
			conn.Write(postgresMessage('E', "SFATAL\x00C"+refuse+"\x00M随便什么话\x00\x00"))
			return
		}
		conn.Write(postgresMessage('R', "\x00\x00\x00\x05salt"))
		_, answer, err := p.read()
		if want := "md5" + md5Hex(md5Hex(fakePassword+"atlhyper")+"salt") + "\x00"; err != nil || string(answer) != want {
			conn.Write(postgresMessage('E', "C28P01\x00\x00"))
			return
		}
		conn.Write(bytes.Join([][]byte{postgresMessage('R', "\x00\x00\x00\x00"), postgresMessage('S', "server_version\x0017.2 (Debian)\x00"), postgresMessage('Z', "I")}, nil))
		p.read()
		conn.Write(bytes.Join([][]byte{postgresMessage('D', postgresCells(cells...)), postgresMessage('C', "SELECT 1\x00"), postgresMessage('Z', "I")}, nil))
	}
}

func TestAskPostgres(t *testing.T) {
	ask := func(password string, serve func(net.Conn)) middleware.DatabaseAnswer {
		return NewStatusRepository().AskDatabase(context.Background(), listen(t, serve), middleware.Account{Kind: middleware.KindPostgreSQL, Username: "atlhyper", Password: middleware.Password(password)})
	}
	if got := ask(fakePassword, fakePostgres("", "f", "100", "1767225600", "f", "0", "NULL")); got.State != "ok" || got.Version != "17.2" || !*got.Primary || got.MaxConnections != 100 || got.Replication != nil {
		t.Errorf("主：%+v", got)
	}
	if got := ask(fakePassword, fakePostgres("", "t", "100", "1767225600", "t", "1", "75")); *got.Primary || !got.Replication.LinkUp || *got.Replication.LagSeconds != 75 {
		t.Errorf("从：%+v %+v", got, got.Replication)
	}
	if got := ask(fakePassword, fakePostgres("", "t", "100", "1767225600", "t", "0", "NULL")); got.Replication.LinkUp || got.Replication.LagSeconds != nil {
		t.Errorf("断了的从：%+v", got.Replication)
	}
	if got := ask(fakePassword, fakePostgres("", "t", "100", "1767225600", "f", "0", "75")); got.Replication != nil {
		t.Errorf("靠归档恢复的没有连接可断：%+v", got.Replication)
	}
	for code, want := range map[string]string{"28P01": "account_rejected", "28000": "refused", "53300": "connections_full", "57P03": "unreachable"} {
		if got := ask(fakePassword, fakePostgres(code)); got.State != want {
			t.Errorf("%s：%s，应当是 %s", code, got.State, want)
		}
	}
	if got := ask("wrong", fakePostgres("")); got.State != "account_rejected" {
		t.Errorf("密码不对：%s", got.State)
	}
	if got := ask(fakePassword, func(c net.Conn) { c.Write([]byte("HTTP/1.1 400 Bad Request\r\n\r\n")) }); got.State != "refused" {
		t.Errorf("不是 PostgreSQL：%s", got.State)
	}
}

func text(s string) string { return string(rune(len(s))) + s }

// fakeMySQL 不记得密码，要走用公钥包起来的那一遍；results 是每一句答的包，空的答没有这种命令
func fakeMySQL(t *testing.T, results map[string][]string) func(net.Conn) {
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	der, _ := x509.MarshalPKIXPublicKey(&key.PublicKey)
	public := pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: der})
	scramble := "abcdefghijklmnopqrst"
	return func(conn net.Conn) {
		m := &mysql{conn: conn, r: bufio.NewReader(conn)}
		m.send([]byte("\x0a8.4.3\x00" + "\x01\x00\x00\x00" + scramble[:8] + "\x00\xff\xff\x2d\x02\x00\xff\xff\x15" + string(make([]byte, 10)) + scramble[8:] + "\x00" + cachingSHA2 + "\x00"))
		if _, err := m.read(); err != nil {
			return
		}
		m.send([]byte{1, 4})
		if asked, err := m.read(); err != nil || asked[0] != 2 {
			return
		}
		m.send(append([]byte{1}, public...))
		sealed, err := m.read()
		if err != nil {
			return
		}
		plain, err := rsa.DecryptOAEP(sha1.New(), nil, key, sealed, nil)
		for i := range plain {
			plain[i] ^= scramble[i%len(scramble)]
		}
		if err != nil || string(plain) != fakePassword+"\x00" {
			m.send([]byte("\xff\x15\x04#28000no"))
			return
		}
		m.send([]byte{0, 0, 0, 2, 0, 0, 0})
		for {
			m.seq = 0
			question, err := m.read()
			if err != nil {
				return
			}
			answer, ok := results[string(question[1:])]
			if !ok {
				m.send([]byte("\xff\x28\x04#42000no")) // 1064
				continue
			}
			for _, packet := range answer {
				m.send([]byte(packet))
			}
		}
	}
}

func table(names []string, row ...string) []string {
	out := []string{string(rune(len(names)))}
	for _, n := range names {
		out = append(out, text("def")+text("")+text("")+text("")+text(n)+text(n))
	}
	out = append(out, "\xfe\x00\x00\x02\x00")
	if row != nil {
		packet := ""
		for _, cell := range row {
			if cell == "NULL" {
				packet += "\xfb"
			} else {
				packet += text(cell)
			}
		}
		out = append(out, packet)
	}
	return append(out, "\xfe\x00\x00\x02\x00")
}

func TestAskMySQL(t *testing.T) {
	const about = "SELECT @@version AS version, @@max_connections AS most, @@read_only AS readonly, @@innodb_buffer_pool_size AS pool"
	version := table([]string{"version", "most", "readonly", "pool"}, "11.4.4-MariaDB-ubu2404", "151", "0", "67108864")
	old := []string{"Slave_IO_Running", "Slave_SQL_Running", "Seconds_Behind_Master"}
	ask := func(password string, results map[string][]string) middleware.DatabaseAnswer {
		return NewStatusRepository().AskDatabase(context.Background(), listen(t, fakeMySQL(t, results)), middleware.Account{Kind: middleware.KindMySQL, Username: "atlhyper", Password: middleware.Password(password)})
	}
	if got := ask(fakePassword, map[string][]string{about: version, "SHOW REPLICA STATUS": table(old)}); got.State != "ok" || got.Version != "11.4.4" || got.MaxConnections != 151 || got.BufferBytes != 67108864 || got.Primary == nil || !*got.Primary {
		t.Errorf("主：%+v", got)
	}
	if got := ask(fakePassword, map[string][]string{about: version, "SHOW SLAVE STATUS": table(old, "Yes", "Yes", "90")}); got.Replication == nil || !got.Replication.LinkUp || *got.Replication.LagSeconds != 90 || *got.Primary {
		t.Errorf("旧写法的从：%+v", got)
	}
	if got := ask(fakePassword, map[string][]string{about: version, "SHOW REPLICA STATUS": table(old, "Yes", "No", "NULL")}); got.Replication == nil || got.Replication.LinkUp || got.Replication.LagSeconds != nil {
		t.Errorf("停了的从：%+v", got.Replication)
	}
	if got := ask("wrong", nil); got.State != "account_rejected" {
		t.Errorf("密码不对：%s", got.State)
	}
	full := listen(t, func(c net.Conn) { (&mysql{conn: c}).send([]byte("\xff\x10\x04Too many connections")) })
	if got := NewStatusRepository().AskDatabase(context.Background(), full, middleware.Account{Kind: middleware.KindMySQL}); got.State != "connections_full" {
		t.Errorf("连接满了：%s", got.State)
	}
}
