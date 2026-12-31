package sqldb

import (
	"bufio"
	"bytes"
	"context"
	"crypto/md5"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha1"
	"crypto/x509"
	"encoding/binary"
	"encoding/hex"
	"encoding/pem"
	"io"
	"net"
	"strings"
	"testing"

	"AtlHyper/model_v3/middleware"
)

// fakePassword 带着各家的写法里有特别意思的几个字符
const fakePassword = `not a'real\"$pass%40word\'`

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

// postgresColumns 问那一句答的各列是什么类型：文字、对错、整数、时刻
var postgresColumns = []uint32{25, 16, 20, 1184, 16, 16, 20}

func postgresTable(cells []string) []byte {
	names, row := binary.BigEndian.AppendUint16(nil, uint16(len(cells))), binary.BigEndian.AppendUint16(nil, uint16(len(cells)))
	for i, c := range cells {
		names = append(names, "c\x00\x00\x00\x00\x00\x00\x00"...)
		names = append(binary.BigEndian.AppendUint32(names, postgresColumns[i]), "\x00\x08\xff\xff\xff\xff\x00\x00"...)
		if c == "NULL" {
			row = binary.BigEndian.AppendUint32(row, 0xffffffff)
			continue
		}
		row = append(binary.BigEndian.AppendUint32(row, uint32(len(c))), c...)
	}
	return append(postgresMessage('T', string(names)), postgresMessage('D', string(row))...)
}

func readPostgres(r *bufio.Reader) string {
	head := make([]byte, 5)
	if _, err := io.ReadFull(r, head); err != nil {
		return ""
	}
	body := make([]byte, binary.BigEndian.Uint32(head[1:])-4)
	io.ReadFull(r, body)
	return string(body)
}

func md5Hex(text string) string {
	sum := md5.Sum([]byte(text))
	return hex.EncodeToString(sum[:])
}

// fakePostgres 用最老的 md5 办法登录，密码对了答一行；refuse 不为空时登录就拒绝
func fakePostgres(refuse string, cells ...string) func(net.Conn) {
	return func(conn net.Conn) {
		r := bufio.NewReader(conn)
		var size [4]byte
		if _, err := io.ReadFull(r, size[:]); err != nil {
			return
		}
		r.Discard(int(binary.BigEndian.Uint32(size[:])) - 4)
		if refuse != "" {
			conn.Write(postgresMessage('E', "SFATAL\x00C"+refuse+"\x00M随便什么话\x00\x00"))
			return
		}
		conn.Write(postgresMessage('R', "\x00\x00\x00\x05salt"))
		if readPostgres(r) != "md5"+md5Hex(md5Hex(fakePassword+"atlhyper")+"salt")+"\x00" {
			conn.Write(postgresMessage('E', "SFATAL\x00C28P01\x00\x00"))
			return
		}
		conn.Write(append(postgresMessage('R', "\x00\x00\x00\x00"), postgresMessage('Z', "I")...))
		if readPostgres(r) != postgresStatus+"\x00" {
			return
		}
		conn.Write(bytes.Join([][]byte{postgresTable(cells), postgresMessage('C', "SELECT 1\x00"), postgresMessage('Z', "I")}, nil))
		readPostgres(r)
	}
}

func TestAskPostgres(t *testing.T) {
	ask := func(password string, serve func(net.Conn)) middleware.DatabaseAnswer {
		return NewStatusRepository().AskDatabase(context.Background(), listen(t, serve), middleware.Account{Kind: middleware.KindPostgreSQL, Username: "atlhyper", Password: middleware.Password(password)})
	}
	if got := ask(fakePassword, fakePostgres("", "17.2 (Debian 17.2-1.pgdg120+1)", "f", "100", "2026-01-01 00:00:00+00", "f", "f", "NULL")); got.State != "ok" || got.Version != "17.2" || !*got.Primary || got.MaxConnections != 100 || got.StartedAt.Unix() != 1767225600 || got.Replication != nil {
		t.Errorf("主：%+v", got)
	}
	if got := ask(fakePassword, fakePostgres("", "17.2 (Debian 17.2-1.pgdg120+1)", "t", "100", "2026-01-01 00:00:00+00", "t", "t", "75")); *got.Primary || !got.Replication.LinkUp || *got.Replication.LagSeconds != 75 {
		t.Errorf("从：%+v %+v", got, got.Replication)
	}
	if got := ask(fakePassword, fakePostgres("", "17.2 (Debian 17.2-1.pgdg120+1)", "t", "100", "2026-01-01 00:00:00+00", "t", "f", "NULL")); got.Replication.LinkUp || got.Replication.LagSeconds != nil {
		t.Errorf("断了的从：%+v", got.Replication)
	}
	if got := ask(fakePassword, fakePostgres("", "17.2 (Debian 17.2-1.pgdg120+1)", "t", "100", "2026-01-01 00:00:00+00", "f", "f", "75")); got.Replication != nil {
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

func text(s string) string { return string([]byte{byte(len(s))}) + s }

// packets MySQL 一个个包：三个字节的长度、一个字节的序号
type packets struct {
	net.Conn
	seq byte
}

func (p *packets) send(body []byte) {
	p.Write(append([]byte{byte(len(body)), byte(len(body) >> 8), byte(len(body) >> 16), p.seq}, body...))
	p.seq++
}

func (p *packets) read() ([]byte, error) {
	var head [4]byte
	if _, err := io.ReadFull(p, head[:]); err != nil {
		return nil, err
	}
	p.seq = head[3] + 1
	body := make([]byte, int(head[0])|int(head[1])<<8|int(head[2])<<16)
	_, err := io.ReadFull(p, body)
	return body, err
}

const mysqlScramble = "abcdefghijklmnopqrst"

func greet(plugin string) []byte {
	return []byte("\x0a8.4.3\x00" + "\x01\x00\x00\x00" + mysqlScramble[:8] + "\x00\xff\xf7\x2d\x02\x00\xff\xff\x15" + string(make([]byte, 10)) + mysqlScramble[8:] + "\x00" + plugin + "\x00")
}

// fakeMySQL 不记得密码，要走用公钥包起来的那一遍；results 是每一句答的包，空的答没有这种命令
func fakeMySQL(t *testing.T, results map[string][]string) func(net.Conn) {
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	der, _ := x509.MarshalPKIXPublicKey(&key.PublicKey)
	public := pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: der})
	return func(conn net.Conn) {
		m := &packets{Conn: conn}
		m.send(greet("caching_sha2_password"))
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
			plain[i] ^= mysqlScramble[i%len(mysqlScramble)]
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
		out = append(out, text("def")+text("")+text("")+text("")+text(n)+text(n)+"\x0c\x2d\x00\xff\x00\x00\x00\xfd\x00\x00\x00\x00\x00")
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
	const about = "SELECT @@version, @@max_connections, @@read_only, @@innodb_buffer_pool_size"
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
	full := listen(t, func(c net.Conn) { (&packets{Conn: c}).send([]byte("\xff\x10\x04Too many connections")) })
	if got := NewStatusRepository().AskDatabase(context.Background(), full, middleware.Account{Kind: middleware.KindMySQL}); got.State != "connections_full" {
		t.Errorf("连接满了：%s", got.State)
	}
}

// ⛔ 有的登录办法是把密码原样发过去：没有加密的、对方要求换成那一种的，都不给
func TestAskMySQL_NeverSendsThePasswordAsIs(t *testing.T) {
	sent := make(chan string, 1)
	address := listen(t, func(conn net.Conn) {
		m := &packets{Conn: conn}
		m.send(greet("mysql_native_password"))
		m.read()
		m.send([]byte("\xfemysql_clear_password\x00"))
		answer, _ := m.read()
		sent <- string(answer)
	})
	got := NewStatusRepository().AskDatabase(t.Context(), address, middleware.Account{Kind: middleware.KindMySQL, Username: "atlhyper", Password: fakePassword})
	if answer := <-sent; got.State != "refused" || strings.Contains(answer, fakePassword) {
		t.Errorf("状态 %s，发过去的是 %q", got.State, answer)
	}
}

// 驱动的报错不往外给；万一以后有人把它写进日志，里面也不能有密码
func TestLogin_ErrorsCarryNoPassword(t *testing.T) {
	hangUp := func(net.Conn) {}
	for name, tc := range map[string]struct {
		kind  string
		tls   bool
		serve func(net.Conn)
		want  string
	}{
		"PostgreSQL 密码不对":   {middleware.KindPostgreSQL, false, fakePostgres("28P01"), "account_rejected"},
		"PostgreSQL 不会加密":   {middleware.KindPostgreSQL, true, func(c net.Conn) { io.ReadFull(c, make([]byte, 8)); c.Write([]byte("N")) }, "refused"},
		"PostgreSQL 没有答就断了": {middleware.KindPostgreSQL, false, hangUp, "unreachable"},
		"MySQL 没有答就断了":      {middleware.KindMySQL, false, hangUp, "unreachable"},
		"MySQL 不会加密": {middleware.KindMySQL, true, func(c net.Conn) {
			(&packets{Conn: c}).send(greet("caching_sha2_password"))
		}, "refused"},
		"不是 MySQL": {middleware.KindMySQL, false, func(c net.Conn) { c.Write([]byte("HTTP/1.1 400 Bad Request\r\n\r\n")) }, "refused"},
	} {
		kind := databases[tc.kind]
		dial := &dialer{ctx: t.Context(), speaks: kind.speaks}
		_, err := kind.login(t.Context(), listen(t, tc.serve), middleware.Account{Kind: tc.kind, Username: "atlhyper", Password: "0123-only-here", TLS: tc.tls}, dial)
		if err == nil || kind.why(err, dial) != tc.want {
			t.Errorf("%s：%v，应当是 %s", name, err, tc.want)
		} else if strings.Contains(err.Error(), "0123-only-here") {
			t.Errorf("%s：报错里有密码", name)
		}
	}
}
