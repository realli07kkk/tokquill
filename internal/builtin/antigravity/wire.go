package antigravity

import (
	"google.golang.org/protobuf/encoding/protowire"

	"github.com/realli07kkk/tokquill/internal/core"
)

// 只从 protobuf 中提取指定的单值字段。跳过其余内容，不反序列化消息正文。
// 目标切片只引用当前行，响应标识和项目标识只保留摘要。
type field struct {
	num   protowire.Number
	raw   *[]byte
	value **int64
}

func blob(n protowire.Number, dst *[]byte) field   { return field{num: n, raw: dst} }
func number(n protowire.Number, dst **int64) field { return field{num: n, value: dst} }

func unpack(data []byte, targets ...field) bool {
	for len(data) > 0 {
		id, kind, n := protowire.ConsumeTag(data)
		if n < 0 || !id.IsValid() || kind == protowire.StartGroupType || kind == protowire.EndGroupType {
			return false
		}
		data = data[n:]
		size := protowire.ConsumeFieldValue(id, kind, data)
		if size < 0 {
			return false
		}
		for _, target := range targets {
			if id != target.num {
				continue
			}
			if target.raw != nil {
				if kind != protowire.BytesType || *target.raw != nil {
					return false
				}
				*target.raw, _ = protowire.ConsumeBytes(data)
			} else {
				if kind != protowire.VarintType || *target.value != nil {
					return false
				}
				v, _ := protowire.ConsumeVarint(data)
				if v > uint64(core.Max) {
					return false
				}
				*target.value = core.Ptr(int64(v))
			}
			break
		}
		data = data[size:]
	}
	return true
}

func timestamp(data []byte) *int64 {
	var sec, ns *int64
	if !unpack(data, number(1, &sec), number(2, &ns)) || sec == nil || *sec > 253402300799 {
		return nil
	}
	ms := *sec * 1000
	if ns != nil {
		if *ns >= 1_000_000_000 {
			return nil
		}
		ms += *ns / 1_000_000
	}
	return &ms
}

type timing struct {
	created  *int64
	duration *int64
}

func decodeStep(data []byte) (string, timing, bool) {
	var usage, id, created, started, finished []byte
	if !unpack(data, blob(1, &created), blob(7, &finished), blob(9, &usage), blob(32, &started)) ||
		!unpack(usage, blob(11, &id)) {
		return "", timing{}, false
	}
	if len(id) == 0 {
		return "", timing{}, true
	}
	t := timing{created: timestamp(created)}
	if a, b := timestamp(started), timestamp(finished); a != nil && b != nil && *b >= *a {
		t.duration = core.Ptr(*b - *a)
	}
	return core.Hash(id), t, true
}

type usage struct {
	id                                            []byte
	input, output, write, read, thinking, visible *int64
}

func (u *usage) decode(data []byte) bool {
	return unpack(data, number(2, &u.input), number(3, &u.output), number(4, &u.write), number(5, &u.read),
		number(9, &u.thinking), number(10, &u.visible), blob(11, &u.id))
}

func (u *usage) counts() bool {
	if u.input == nil && u.output == nil && u.write == nil && u.read == nil && u.thinking == nil && u.visible == nil {
		return false
	}
	// 输出合计一般已经包含思考。另有拆分的响应时只补齐未含的部分。
	if u.visible != nil || u.thinking != nil {
		var combined int64
		if u.visible != nil {
			combined += *u.visible
		}
		if u.thinking != nil {
			combined += *u.thinking
		}
		if u.output == nil || *u.output < combined {
			u.output = &combined
		}
	}
	// 有实际计数的 ModelUsageStats 中，两项缓存是无 presence 的 proto3
	// 无符号标量，零值在编码时省略。不能把整个用量缺失也视为零。
	if u.read == nil {
		u.read = core.Ptr(int64(0))
	}
	if u.write == nil {
		u.write = core.Ptr(int64(0))
	}
	return true
}
