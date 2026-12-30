package otlpbody

import (
	"unicode/utf8"

	"google.golang.org/protobuf/encoding/protowire"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoreflect"
)

// Decode 解开并读进 into；不是这一种时返回 ErrUnreadable。
//
// 有的语言的 SDK 不核对文字合不合法，而这里的 protobuf 库遇到一个不合法的字就整批不认：那时把不合法的字节换成 ? 再读一次，
// 一条里的一个坏字，不丢掉同一批里别的应用的。
func Decode(body []byte, encoding string, into proto.Message) error {
	raw, err := Unpack(body, encoding)
	if err != nil {
		return err
	}
	if proto.Unmarshal(raw, into) == nil {
		return nil
	}
	raw = append([]byte(nil), raw...)
	if !mend(raw, into.ProtoReflect().Descriptor(), 0) || proto.Unmarshal(raw, into) != nil {
		return ErrUnreadable
	}
	return nil
}

// maxDepth 嵌套最多几层：一串里套一串可以没有底
const maxDepth = 64

// mend 就地把文字里不合法的字节换成 ?（长度不变）；拆不开时返回 false
func mend(raw []byte, message protoreflect.MessageDescriptor, depth int) bool {
	if depth > maxDepth {
		return false
	}
	for len(raw) > 0 {
		number, kind, n := protowire.ConsumeTag(raw)
		if n < 0 {
			return false
		}
		raw = raw[n:]
		if n = protowire.ConsumeFieldValue(number, kind, raw); n < 0 {
			return false
		}
		if field := message.Fields().ByNumber(number); kind == protowire.BytesType && field != nil {
			value, _ := protowire.ConsumeBytes(raw)
			switch field.Kind() {
			case protoreflect.StringKind:
				mendText(value)
			case protoreflect.MessageKind:
				if !mend(value, field.Message(), depth+1) {
					return false
				}
			}
		}
		raw = raw[n:]
	}
	return true
}

func mendText(text []byte) {
	for i := 0; i < len(text); {
		r, size := utf8.DecodeRune(text[i:])
		if r == utf8.RuneError && size == 1 {
			text[i] = '?'
		}
		i += size
	}
}
