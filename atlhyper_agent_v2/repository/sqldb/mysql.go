package sqldb

import (
	"bufio"
	"bytes"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha1"
	"crypto/sha256"
	"crypto/x509"
	"encoding/binary"
	"encoding/pem"
	"io"
	"net"
	"strconv"
	"strings"

	"AtlHyper/model_v3/middleware"
)

const (
	nativePassword = "mysql_native_password"
	cachingSHA2    = "caching_sha2_password"

	mysqlLongPassword = 0x1
	mysqlProtocol41   = 0x200
	mysqlTLS          = 0x800
	mysqlTransactions = 0x2000
	mysqlSecure       = 0x8000
	mysqlPluginAuth   = 0x80000
	mysqlUTF8         = 45
)

// 它自己的错误代号
const (
	mysqlTooMany       = 1040
	mysqlNoSuchCommand = 1064
	mysqlUserFull      = 1203
)

type mysqlError struct{ code int }

func (e mysqlError) Error() string { return "MySQL 不答应：" + strconv.Itoa(e.code) }

type mysql struct {
	conn net.Conn
	r    *bufio.Reader
	seq  byte
	tls  bool
}

func askMySQL(conn net.Conn, account middleware.Account) (out middleware.DatabaseAnswer, err error) {
	m := &mysql{conn: conn, r: bufio.NewReader(conn)}
	if err := m.login(account); err != nil {
		return out, loginRefusal(err)
	}
	about, err := m.query("SELECT @@version AS version, @@max_connections AS most, @@read_only AS readonly")
	if err != nil {
		return out, loginRefusal(err)
	}
	if len(about) != 1 {
		return out, errNotThisProtocol
	}
	out.Version, _, _ = strings.Cut(about[0]["version"], "-") // 8.4.3、11.4.4-MariaDB-ubu2404
	out.MaxConnections, _ = strconv.ParseInt(about[0]["most"], 10, 64)

	// 8.0.22 起与 MariaDB 10.5 起是 REPLICA，更早的只有 SLAVE
	sources, err := m.query("SHOW REPLICA STATUS")
	if e, ok := err.(mysqlError); ok && e.code == mysqlNoSuchCommand {
		sources, err = m.query("SHOW SLAVE STATUS")
	}
	if _, ok := err.(mysqlError); ok {
		return out, nil // 账号没有看复制的权限：是主是从、断没断都说不准，不写
	}
	if err != nil {
		return out, err
	}
	if len(sources) == 0 {
		if about[0]["readonly"] == "0" {
			primary := true
			out.Primary = &primary
		}
		return out, nil
	}
	primary := false
	out.Primary, out.Replication = &primary, replicationOf(sources)
	return out, nil
}

// replicationOf 跟着几个主时，一个断了就算断，落后取最多的。取与放是两个线程，停了哪个都不再跟
func replicationOf(sources []map[string]string) *middleware.Replication {
	out := &middleware.Replication{LinkUp: true}
	for _, one := range sources {
		either := func(now, before string) string {
			if v, ok := one[now]; ok {
				return v
			}
			return one[before]
		}
		if either("Replica_IO_Running", "Slave_IO_Running") != "Yes" || either("Replica_SQL_Running", "Slave_SQL_Running") != "Yes" {
			out.LinkUp = false
		}
		if behind, err := strconv.ParseInt(either("Seconds_Behind_Source", "Seconds_Behind_Master"), 10, 64); err == nil && (out.LagSeconds == nil || behind > *out.LagSeconds) {
			out.LagSeconds = &behind
		}
	}
	return out
}

func loginRefusal(err error) error {
	e, ok := err.(mysqlError)
	if !ok {
		return err
	}
	state := middleware.StateRefused
	switch e.code {
	case 1045, 1698: // 用户名或密码不对；这个用户不许用密码登录
		state = middleware.StateAccountRejected
	case mysqlTooMany, mysqlUserFull:
		state = middleware.StateFull
	}
	return refusal{state, strconv.Itoa(e.code)}
}

func (m *mysql) read() ([]byte, error) {
	var head [4]byte
	if _, err := io.ReadFull(m.r, head[:]); err != nil {
		return nil, err
	}
	size := int(head[0]) | int(head[1])<<8 | int(head[2])<<16
	if size == 0 || size > maxMessage {
		return nil, errNotThisProtocol
	}
	m.seq = head[3] + 1
	body := make([]byte, size)
	if _, err := io.ReadFull(m.r, body); err != nil {
		return nil, err
	}
	if body[0] == 0xff && size >= 3 {
		return nil, mysqlError{int(binary.LittleEndian.Uint16(body[1:]))}
	}
	return body, nil
}

func (m *mysql) send(body []byte) error {
	head := []byte{byte(len(body)), byte(len(body) >> 8), byte(len(body) >> 16), m.seq}
	m.seq++
	_, err := m.conn.Write(append(head, body...))
	return err
}

func (m *mysql) login(a middleware.Account) error {
	hello, err := m.read()
	if err != nil {
		return err
	}
	scramble, plugin, err := greeting(hello)
	if err != nil {
		return err
	}
	flags := uint32(mysqlLongPassword | mysqlProtocol41 | mysqlTransactions | mysqlSecure | mysqlPluginAuth)
	if a.TLS {
		flags |= mysqlTLS
	}
	head := binary.LittleEndian.AppendUint32(nil, flags)
	head = binary.LittleEndian.AppendUint32(head, maxMessage)
	head = append(append(head, mysqlUTF8), make([]byte, 23)...)
	if a.TLS {
		if err := m.send(head); err != nil {
			return err
		}
		m.conn, m.tls = encrypted(m.conn), true
		m.r = bufio.NewReader(m.conn)
	}
	if plugin != nativePassword { // 它说的默认办法不会时先照新的来，对不上它会要求换
		plugin = cachingSHA2
	}
	proof := prove(plugin, string(a.Password), scramble)
	body := append(append(head, a.Username...), 0, byte(len(proof)))
	if err := m.send(append(append(append(body, proof...), plugin...), 0)); err != nil {
		return err
	}
	for {
		reply, err := m.read()
		if err != nil {
			return err
		}
		switch reply[0] {
		case 0x00:
			return nil
		case 0xfe: // 这个用户要用另一种办法
			name, rest, _ := bytes.Cut(reply[1:], []byte{0})
			plugin, scramble = string(name), bytes.TrimSuffix(rest, []byte{0})
			if plugin != nativePassword && plugin != cachingSHA2 { // ⛔ 有的办法是把密码原样发过去
				return refusal{middleware.StateRefused, "登录的办法不会"}
			}
			if err := m.send(prove(plugin, string(a.Password), scramble)); err != nil {
				return err
			}
		case 0x01:
			if len(reply) < 2 || reply[1] != 4 { // 3 是记得这个密码，接着就是答应
				continue
			}
			if err := m.proveInFull(string(a.Password), scramble); err != nil {
				return err
			}
		default:
			return errNotThisProtocol
		}
	}
}

// proveInFull 对方不记得这个密码（刚起来、刚建的用户）：加密的连接里直接给，没有加密的用它的公钥包起来
func (m *mysql) proveInFull(password string, scramble []byte) error {
	plain := append([]byte(password), 0)
	if m.tls {
		return m.send(plain)
	}
	if err := m.send([]byte{2}); err != nil {
		return err
	}
	reply, err := m.read()
	if err != nil {
		return err
	}
	block, _ := pem.Decode(reply[1:])
	if block == nil {
		return errNotThisProtocol
	}
	parsed, err := x509.ParsePKIXPublicKey(block.Bytes)
	key, ok := parsed.(*rsa.PublicKey)
	if err != nil || !ok || len(scramble) == 0 {
		return errNotThisProtocol
	}
	for i := range plain {
		plain[i] ^= scramble[i%len(scramble)]
	}
	sealed, err := rsa.EncryptOAEP(sha1.New(), rand.Reader, key, plain, nil)
	if err != nil {
		return err
	}
	return m.send(sealed)
}

// greeting 连上时它先说的：这一次的随机数、默认的登录办法
func greeting(body []byte) (scramble []byte, plugin string, err error) {
	if body[0] != 10 {
		return nil, "", errNotThisProtocol
	}
	_, rest, ok := bytes.Cut(body[1:], []byte{0})
	if !ok || len(rest) < 44 {
		return nil, "", errNotThisProtocol
	}
	scramble = append(scramble, rest[4:12]...)
	size := max(13, int(rest[20])-8)
	if len(rest) < 31+size {
		return nil, "", errNotThisProtocol
	}
	scramble = append(scramble, bytes.TrimSuffix(rest[31:31+size], []byte{0})...)
	name, _, _ := bytes.Cut(rest[31+size:], []byte{0})
	return scramble, string(name), nil
}

// prove 证明知道密码，密码本身不过网
func prove(plugin, password string, scramble []byte) []byte {
	hash := func(parts ...[]byte) []byte {
		if plugin == nativePassword {
			sum := sha1.Sum(bytes.Join(parts, nil))
			return sum[:]
		}
		sum := sha256.Sum256(bytes.Join(parts, nil))
		return sum[:]
	}
	once := hash([]byte(password))
	twice := hash(once)
	other := hash(scramble, twice)
	if plugin == cachingSHA2 {
		other = hash(twice, scramble)
	}
	for i := range once {
		once[i] ^= other[i]
	}
	return once
}

// query 每行按列名取；空值没有那一项
func (m *mysql) query(sql string) (rows []map[string]string, err error) {
	m.seq = 0
	if err := m.send(append([]byte{3}, sql...)); err != nil {
		return nil, err
	}
	first, err := m.read()
	if err != nil {
		return nil, err
	}
	var names []string
	for range int(first[0]) {
		column, err := m.read()
		if err != nil {
			return nil, err
		}
		fields, _ := lengthEncoded(column, 5) // 库、表的几项在前，第五个是列名
		if len(fields) < 5 || fields[4] == nil {
			return nil, errNotThisProtocol
		}
		names = append(names, *fields[4])
	}
	if _, err := m.read(); err != nil { // 列说完了
		return nil, err
	}
	for {
		body, err := m.read()
		if err != nil {
			return nil, err
		}
		if body[0] == 0xfe && len(body) < 9 {
			return rows, nil
		}
		fields, ok := lengthEncoded(body, len(names))
		if !ok {
			return nil, errNotThisProtocol
		}
		row := map[string]string{}
		for i, name := range names {
			if fields[i] != nil {
				row[name] = *fields[i]
			}
		}
		rows = append(rows, row)
	}
}

// lengthEncoded 前 n 个带长度的字符串；空值是 nil
func lengthEncoded(body []byte, n int) (out []*string, ok bool) {
	for range n {
		if len(body) == 0 {
			return out, false
		}
		size, head := int(body[0]), 1
		switch body[0] {
		case 0xfb:
			out, body = append(out, nil), body[1:]
			continue
		case 0xfc:
			head = 3
		case 0xfd:
			head = 4
		}
		if len(body) < head {
			return out, false
		}
		for i := head - 1; i >= 1; i-- {
			if i == head-1 {
				size = 0
			}
			size = size<<8 | int(body[i])
		}
		if len(body) < head+size {
			return out, false
		}
		text := string(body[head : head+size])
		out, body = append(out, &text), body[head+size:]
	}
	return out, true
}
