package service

import (
	"encoding/json"
	"fmt"
	"github.com/realli07kkk/tokquill/internal/platform"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

const maxLog int64 = 2 << 30

var logName = regexp.MustCompile("^scan-[0-9]{4}-[0-9]{2}-[0-9]{2}-[0-9]{6}\\.jsonl$")

// 只记录受控阶段、结果和数量。日志写入失败不得改变事务或返回码。
type scanLog struct {
	At         int64  `json:"at_ms"`
	Stage      string `json:"stage"`
	Code       string `json:"code"`
	Elapsed    int64  `json:"elapsed_ms"`
	Inserted   int64  `json:"inserted"`
	Duplicates int64  `json:"duplicates"`
	Skipped    int64  `json:"skipped"`
}

func record(work string, start time.Time, stage string, err error, rep Report) {
	now := time.Now().UTC()
	m := scanLog{At: now.UnixMilli(), Stage: stage, Code: "OK", Elapsed: time.Since(start).Milliseconds()}
	if err != nil {
		m.Code = string(Code(err))
	}
	for _, r := range rep.Results {
		m.Inserted += r.Inserted
		m.Duplicates += r.Duplicates
		m.Skipped += r.Skipped
	}
	b, e := json.Marshal(m)
	if e != nil {
		return
	}
	appendLog(filepath.Join(work, "logs"), now, append(b, 10), maxLog)
}
func appendLog(dir string, now time.Time, b []byte, limit int64) {
	if os.MkdirAll(dir, 0700) != nil || !platform.Regular(dir, true) {
		return
	}
	files, e := os.ReadDir(dir)
	if e != nil {
		return
	}
	var names []string
	for _, f := range files {
		if logName.MatchString(f.Name()) && platform.Regular(filepath.Join(dir, f.Name()), false) {
			names = append(names, f.Name())
		}
	}
	prefix := "scan-" + now.UTC().Format(time.DateOnly) + "-"
	name := ""
	index := 0
	for i := len(names) - 1; i >= 0; i-- {
		n := names[i]
		if !strings.HasPrefix(n, prefix) {
			continue
		}
		st, err := os.Stat(filepath.Join(dir, n))
		if err != nil {
			return
		}
		if st.Size()+int64(len(b)) <= limit {
			name = n
		}
		last, _ := strconv.Atoi(n[len(prefix) : len(prefix)+6])
		index = last + 1
		break
	}
	flags := os.O_WRONLY | os.O_APPEND
	if name == "" {
		if index > 999999 {
			return
		}
		name = fmt.Sprintf("%s%06d.jsonl", prefix, index)
		flags |= os.O_CREATE | os.O_EXCL
		names = append(names, name)
		slices.Sort(names)
	}
	f, e := os.OpenFile(filepath.Join(dir, name), flags, 0600)
	if e != nil {
		return
	}
	_, e = f.Write(b)
	if err := f.Close(); e != nil || err != nil {
		return
	}
	for len(names) > 7 {
		os.Remove(filepath.Join(dir, names[0]))
		names = names[1:]
	}
}
