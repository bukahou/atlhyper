package sqldb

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
