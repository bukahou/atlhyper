package replace

import (
	"errors"
	"strconv"
	"strings"
	"time"

	"AtlHyper/model_v3/machine"
)

// Record 一次更换怎样了。写在 Trying、Outcome 里，平时跑着的那个服务来看
type Record struct {
	Result  Result
	Reason  machine.UpdateReason // 没有换成时
	Version string               // 换成哪一版；没有读懂发布说明时为空
	From    string               // 换之前是哪一版
	At      time.Time
}

// Result 怎样了
type Result string

const (
	ResultTrying Result = "trying" // 换上了，正在看成不成
	ResultOK     Result = "ok"
	ResultKept   Result = "kept" // 没有换成，用着的还是原来那一份
)

func (r Record) encode() []byte {
	return []byte("result=" + string(r.Result) + "\nreason=" + string(r.Reason) + "\nversion=" + r.Version + "\nfrom=" + r.From + "\nat=" + strconv.FormatInt(r.At.UnixNano(), 10) + "\n")
}

var errRecord = errors.New("读不懂这一条记录")

// maxRecord 一条记录最多多大
const maxRecord = 1 << 10

// ReadRecord 读一条；没有这个文件时返回 fs.ErrNotExist
func ReadRecord(file string) (Record, error) {
	content, err := readPlain(file, maxRecord)
	if err != nil {
		return Record{}, err
	}
	values := map[string]string{}
	for line := range strings.Lines(string(content)) {
		key, value, _ := strings.Cut(strings.TrimSuffix(line, "\n"), "=")
		values[key] = value
	}
	at, err := strconv.ParseInt(values["at"], 10, 64)
	r := Record{Result: Result(values["result"]), Reason: machine.UpdateReason(values["reason"]), Version: values["version"], From: values["from"], At: time.Unix(0, at)}
	if err != nil || r.Result != ResultTrying && r.Result != ResultOK && r.Result != ResultKept {
		return Record{}, errRecord
	}
	return r, nil
}
