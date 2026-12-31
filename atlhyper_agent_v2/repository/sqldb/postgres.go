package sqldb

import (
	"bufio"
	"crypto/hmac"
	"crypto/md5"
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"io"
	"net"
	"strconv"
	"strings"
	"time"

	"AtlHyper/model_v3/middleware"
)

const (
	postgresProtocol = 3 << 16
	postgresAskTLS   = 80877103
	scramSHA256      = "SCRAM-SHA-256"
	// maxIterations 正常是 4096；对方给一个大得离谱的数时不陪它算
	maxIterations = 1_000_000
)

// postgresStatus 备库的落后：收到的都放完了就是 0，不看上一笔是多久以前的（主上没有人写时它会一直变大）。
// primary_conninfo 里可能有密码，只问写没写
const postgresStatus = `SELECT pg_is_in_recovery(), current_setting('max_connections'), extract(epoch FROM pg_postmaster_start_time())::bigint,
	coalesce(current_setting('primary_conninfo', true), '') <> '', (SELECT count(*) FROM pg_stat_wal_receiver WHERE status = 'streaming'),
	CASE WHEN pg_last_wal_receive_lsn() = pg_last_wal_replay_lsn() THEN 0 ELSE extract(epoch FROM now() - pg_last_xact_replay_timestamp())::bigint END`

type postgres struct {
	conn    net.Conn
	r       *bufio.Reader
	version string
}

func askPostgres(conn net.Conn, account middleware.Account) (out middleware.DatabaseAnswer, err error) {
	if account.TLS {
		if err := binary.Write(conn, binary.BigEndian, []uint32{8, postgresAskTLS}); err != nil {
			return out, err
		}
		var can [1]byte
		if _, err := io.ReadFull(conn, can[:]); err != nil {
			return out, err
		}
		if can[0] != 'S' {
			return out, refusal{middleware.StateRefused, "不会加密"}
		}
		conn = encrypted(conn)
	}
	p := &postgres{conn: conn, r: bufio.NewReader(conn)}
	if err := p.login(account); err != nil {
		return out, err
	}
	row, err := p.queryRow(postgresStatus)
	if err != nil {
		return out, err
	}
	if len(row) != 6 {
		return out, errNotThisProtocol
	}
	primary := row[0] == "f"
	out.Version, out.Primary = p.version, &primary
	out.MaxConnections, _ = strconv.ParseInt(row[1], 10, 64)
	if at, err := strconv.ParseInt(row[2], 10, 64); err == nil {
		started := time.Unix(at, 0).UTC()
		out.StartedAt = &started
	}
	if !primary && row[3] == "t" { // 没有写跟着谁的是靠归档的文件恢复的，没有连接可断
		out.Replication = &middleware.Replication{LinkUp: row[4] != "0"}
		if behind, err := strconv.ParseInt(row[5], 10, 64); err == nil {
			behind = max(behind, 0)
			out.Replication.LagSeconds = &behind
		}
	}
	return out, nil
}

func (p *postgres) send(kind byte, body string) error {
	message := []byte{}
	if kind != 0 {
		message = append(message, kind)
	}
	message = binary.BigEndian.AppendUint32(message, uint32(len(body)+4))
	_, err := p.conn.Write(append(message, body...))
	return err
}

func (p *postgres) read() (kind byte, body []byte, err error) {
	var head [5]byte
	if _, err := io.ReadFull(p.r, head[:]); err != nil {
		return 0, nil, err
	}
	size := binary.BigEndian.Uint32(head[1:])
	if size < 4 || size > maxMessage {
		return 0, nil, errNotThisProtocol
	}
	body = make([]byte, size-4)
	if _, err := io.ReadFull(p.r, body); err != nil {
		return 0, nil, err
	}
	switch head[0] {
	case 'E':
		return 0, nil, postgresRefusal(body)
	case 'S':
		if name, value, _ := strings.Cut(string(body), "\x00"); name == "server_version" {
			p.version, _, _ = strings.Cut(strings.TrimRight(value, "\x00"), " ") // 17.2 (Debian 17.2-1.pgdg120+1)
		}
	}
	return head[0], body, nil
}

// postgresRefusal 按它给的 SQLSTATE 分，不看文案
func postgresRefusal(body []byte) error {
	for field := range strings.SplitSeq(string(body), "\x00") {
		if code, ok := strings.CutPrefix(field, "C"); ok {
			switch code {
			case "28P01": // 密码不对，没有这个用户也这样答
				return refusal{middleware.StateAccountRejected, code}
			case "53300":
				return refusal{middleware.StateFull, code}
			case "57P03": // 正在起来、正在停
				return refusal{middleware.StateUnreachable, code}
			}
			return refusal{middleware.StateRefused, code} // 28000 是 pg_hba 不让这样连，42501 是没有 pg_monitor
		}
	}
	return errNotThisProtocol
}

func (p *postgres) login(a middleware.Account) error {
	if err := p.send(0, string(binary.BigEndian.AppendUint32(nil, postgresProtocol))+"user\x00"+a.Username+"\x00database\x00postgres\x00application_name\x00atlhyper\x00\x00"); err != nil {
		return err
	}
	var proof *scram
	for {
		kind, body, err := p.read()
		if err != nil {
			return err
		}
		if kind == 'Z' {
			return nil
		}
		if kind != 'R' {
			continue
		}
		if len(body) < 4 {
			return errNotThisProtocol
		}
		var reply string
		way, body := binary.BigEndian.Uint32(body), body[4:]
		switch way {
		case 0:
			continue
		case 3:
			reply = string(a.Password) + "\x00"
		case 5:
			reply = "md5" + md5Hex(md5Hex(string(a.Password)+a.Username)+string(body)) + "\x00"
		case 10:
			if !strings.Contains("\x00"+string(body), "\x00"+scramSHA256+"\x00") {
				return refusal{middleware.StateRefused, "登录的办法不会"}
			}
			proof = newScram(string(a.Password), rand.Text())
			reply = scramSHA256 + "\x00" + string(binary.BigEndian.AppendUint32(nil, uint32(len(proof.first())))) + proof.first()
		case 11:
			if proof == nil {
				return errNotThisProtocol
			}
			if reply, err = proof.final(string(body)); err != nil {
				return err
			}
		case 12:
			if proof == nil || !proof.verified(string(body)) {
				return refusal{middleware.StateRefused, "对方证明不了自己知道密码"}
			}
			continue
		default:
			return refusal{middleware.StateRefused, "登录的办法不会"}
		}
		if err := p.send('p', reply); err != nil {
			return err
		}
	}
}

func md5Hex(text string) string {
	sum := md5.Sum([]byte(text))
	return hex.EncodeToString(sum[:])
}

func (p *postgres) queryRow(sql string) (row []string, err error) {
	if err := p.send('Q', sql+"\x00"); err != nil {
		return nil, err
	}
	for {
		kind, body, err := p.read()
		if err != nil {
			return nil, err
		}
		switch kind {
		case 'Z':
			return row, nil
		case 'D':
			if row, err = postgresRow(body); err != nil {
				return nil, err
			}
		}
	}
}

// postgresRow 空值写成空字符串
func postgresRow(body []byte) (row []string, err error) {
	if len(body) < 2 {
		return nil, errNotThisProtocol
	}
	for body = body[2:]; len(body) >= 4; {
		size := int32(binary.BigEndian.Uint32(body))
		body = body[4:]
		if size < 0 {
			row = append(row, "")
			continue
		}
		if int(size) > len(body) {
			return nil, errNotThisProtocol
		}
		row, body = append(row, string(body[:size])), body[size:]
	}
	return row, nil
}

// scram RFC 5802、7677：密码不过网，两边各自证明知道它
type scram struct {
	password, nonce string
	signature       []byte
}

func newScram(password, nonce string) *scram { return &scram{password: password, nonce: nonce} }

func (s *scram) bare() string  { return "n=,r=" + s.nonce }
func (s *scram) first() string { return "n,," + s.bare() }

func (s *scram) final(server string) (string, error) { return s.finalFor(s.bare(), server) }

func (s *scram) finalFor(bare, server string) (string, error) {
	fields := scramFields(server)
	salt, err := base64.StdEncoding.DecodeString(fields["s"])
	rounds, roundsErr := strconv.Atoi(fields["i"])
	if err != nil || roundsErr != nil || rounds < 1 || rounds > maxIterations || !strings.HasPrefix(fields["r"], s.nonce) {
		return "", errNotThisProtocol
	}
	salted, err := pbkdf2.Key(sha256.New, s.password, salt, rounds, sha256.Size)
	if err != nil {
		return "", err
	}
	final := "c=biws,r=" + fields["r"]
	signed := bare + "," + server + "," + final
	key := mac(salted, "Client Key")
	stored := sha256.Sum256(key)
	for i, b := range mac(stored[:], signed) {
		key[i] ^= b
	}
	s.signature = mac(mac(salted, "Server Key"), signed)
	return final + ",p=" + base64.StdEncoding.EncodeToString(key), nil
}

func (s *scram) verified(server string) bool {
	got, err := base64.StdEncoding.DecodeString(scramFields(server)["v"])
	return err == nil && s.signature != nil && hmac.Equal(got, s.signature)
}

func scramFields(text string) map[string]string {
	out := map[string]string{}
	for one := range strings.SplitSeq(text, ",") {
		if key, value, ok := strings.Cut(one, "="); ok {
			out[key] = value
		}
	}
	return out
}

func mac(key []byte, text string) []byte {
	h := hmac.New(sha256.New, key)
	h.Write([]byte(text))
	return h.Sum(nil)
}
