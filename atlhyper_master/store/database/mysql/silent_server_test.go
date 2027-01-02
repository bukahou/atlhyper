package mysql

import (
	"encoding/binary"
	"io"
	"net"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/store/database"
)

// silentServer 一个假的服务端：登录、平常的语句都回「好了」；语句里有 stuck 的收下、不回话，连接也不断
type silentServer struct {
	net.Listener
	stuck    string
	accepted atomic.Int64
}

func startSilentServer(t *testing.T, stuck string) *silentServer {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	s := &silentServer{Listener: listener, stuck: stuck}
	t.Cleanup(func() { _ = listener.Close() })
	go func() {
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			s.accepted.Add(1)
			go s.serve(conn)
		}
	}()
	return s
}

func (s *silentServer) config(params string) database.Config {
	return database.Config{Type: "mysql", DSN: "alice:" + testPassword + "@tcp(" + s.Addr().String() + ")/atlhyper" + params}
}

func (s *silentServer) serve(conn net.Conn) {
	defer conn.Close()
	// 协议第 10 版的问候：版本、连接号、前 8 个字节的随机数、能力（4.1 协议、安全登录、插件登录）、字符集、状态、后 12 个字节的随机数、登录办法
	const capabilities = 1<<9 | 1<<15 | 1<<19 | 1<<3
	hello := append([]byte{10}, "8.4.13-silent\x00"...)
	hello = append(hello, 1, 0, 0, 0)
	hello = append(hello, "abcdefgh\x00"...)
	hello = binary.LittleEndian.AppendUint16(hello, capabilities&0xffff)
	hello = append(hello, 46, 2, 0)
	hello = binary.LittleEndian.AppendUint16(hello, capabilities>>16)
	hello = append(hello, 21)
	hello = append(hello, make([]byte, 10)...)
	hello = append(hello, "ijklmnopqrst\x00mysql_native_password\x00"...)
	if writePacket(conn, 0, hello) != nil {
		return
	}
	for {
		asked, sequence, err := readPacket(conn)
		if err != nil || len(asked) == 1 && asked[0] == 1 { // 断了，或客户端说要走
			return
		}
		if s.stuck != "" && strings.Contains(string(asked), s.stuck) {
			_, _ = io.Copy(io.Discard, conn) // 一直等到客户端断开
			return
		}
		if writePacket(conn, sequence+1, []byte{0, 0, 0, 2, 0, 0, 0}) != nil { // 好了，影响 0 行
			return
		}
	}
}

func writePacket(w io.Writer, sequence byte, payload []byte) error {
	_, err := w.Write(append([]byte{byte(len(payload)), byte(len(payload) >> 8), byte(len(payload) >> 16), sequence}, payload...))
	return err
}

func readPacket(r io.Reader) (payload []byte, sequence byte, err error) {
	var head [4]byte
	if _, err := io.ReadFull(r, head[:]); err != nil {
		return nil, 0, err
	}
	payload = make([]byte, int(head[0])|int(head[1])<<8|int(head[2])<<16)
	_, err = io.ReadFull(r, payload)
	return payload, head[3], err
}

// 服务端收下了不回话：单独一句、提交那一步都在时限内出错；占着的那条连接不再用，下一句换一条新的照样做得成
func TestOpen_SilentServer(t *testing.T) {
	for stuck, do := range map[string]func(*testing.T, *testDatabase) error{
		"stuck": func(_ *testing.T, db *testDatabase) error {
			_, err := db.Exec(`UPDATE stuck SET v = 1`)
			return err
		},
		"COMMIT": func(t *testing.T, db *testDatabase) error {
			tx, err := db.Begin()
			if err != nil {
				t.Fatal(err)
			}
			if _, err := tx.Exec(`UPDATE fine SET v = 1`); err != nil {
				t.Fatal(err)
			}
			return tx.Commit()
		},
	} {
		t.Run(stuck, func(t *testing.T) {
			server := startSilentServer(t, stuck)
			conn, err := open(server.config("?readTimeout=200ms"))
			if err != nil {
				t.Fatal(err)
			}
			defer conn.Close()
			db := &testDatabase{DB: conn, t: t}
			from := time.Now()
			if err := do(t, db); err == nil || time.Since(from) > 10*time.Second {
				t.Errorf("用了 %s，得到 %v", time.Since(from), err)
			}
			if n := server.accepted.Load(); n != 1 {
				t.Fatalf("到这里应当只连过 1 次，连了 %d 次", n)
			}
			db.exec(`UPDATE fine SET v = 2`)
			if n := server.accepted.Load(); n != 2 {
				t.Errorf("不回话的那条连接又被拿来用了：一共连了 %d 次", n)
			}
		})
	}
}

// 地址里没写的各 30 秒，写了的照地址的；升级表结构的那一条不设，地址里写了也不设：改大表可能很久
func TestConnectConfig_TimeLimits(t *testing.T) {
	const address = "alice:" + testPassword + "@tcp(db.example.com:3306)/atlhyper"
	for _, c := range []struct {
		params       string
		forMigration bool
		read, write  time.Duration
	}{
		{"", false, 30 * time.Second, 30 * time.Second},
		{"?readTimeout=2m", false, 2 * time.Minute, 30 * time.Second},
		{"?writeTimeout=5s", false, 30 * time.Second, 5 * time.Second},
		{"", true, 0, 0},
		{"?readTimeout=2m&writeTimeout=5s", true, 0, 0},
	} {
		cfg, err := connectConfig(database.Config{DSN: address + c.params, ForMigration: c.forMigration})
		if err != nil {
			t.Fatal(err)
		}
		if cfg.ReadTimeout != c.read || cfg.WriteTimeout != c.write {
			t.Errorf("%q、升级用的 %v：读 %s、写 %s，应是 %s、%s", c.params, c.forMigration, cfg.ReadTimeout, cfg.WriteTimeout, c.read, c.write)
		}
	}
}
