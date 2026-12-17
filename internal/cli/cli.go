package cli

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"github.com/realli07kkk/tokquill/internal/agent"
	"github.com/realli07kkk/tokquill/internal/config"
	"github.com/realli07kkk/tokquill/internal/core"
	"github.com/realli07kkk/tokquill/internal/platform"
	"github.com/realli07kkk/tokquill/internal/service"
	"io"
	"strings"
	"time"
)

const Usage = `TokQuill  本地 Agent 用量统计

tokquill [--workspace DIR] [--json] [命令]

  status | agents | plugins list
  agents enable ID (--default | --root DIR [--root DIR ...]) [--allow-shared-root]
  agents disable ID
  plugins inspect DIR
  plugins trust DIR --fingerprint SHA256
  plugins revoke ID
  rescan [--agent ID [--root-id ID] [--replay]]
  overview [--from YYYY-MM-DD --to YYYY-MM-DD] [--group-by day|hour|agent|project|model]
  recent events [--limit 50 --cursor CURSOR]

两种查询均可用 --agent ID --model MODEL --project KEY --from DATE --to DATE
日期按 UTC，结束日不含在内。无命令打开桌面。信任后插件将以当前用户权限执行。`

type Problem struct {
	Code    core.Code `json:"code"`
	Message string    `json:"message"`
	Retry   bool      `json:"retryable"`
}
type Envelope struct {
	Version int      `json:"api_version"`
	OK      bool     `json:"ok"`
	Data    any      `json:"data"`
	Error   *Problem `json:"error"`
}

func Wrap(data any, e error) Envelope {
	out := Envelope{Version: 1, OK: e == nil, Data: data}
	if e != nil {
		code := service.Code(e)
		msg := map[int]string{1: "内部错误", 2: "请检查命令参数", 3: "请检查配置、版本与授权", 5: "工作区忙，请稍后重试", 6: "数据库或数据完整性错误", 7: "来源扫描未完成"}[service.Exit(e)]
		if v := map[core.Code]string{core.Untrusted: "插件或目录未获授权，请重新核对", core.Config: "配置无效，请检查版本和文件权限", "CONFIG_CHANGED": "设置已被修改，请刷新", "ROOT_OVERLAP": "目录重复或嵌套，请分开授权", "NO_DEFAULT_DIR": "默认目录不可用，请自行指定目录", core.Denied: "无法访问所选目录", core.Incompatible: "版本或数据库结构不兼容"}[code]; v != "" {
			msg = v
		}
		out.Error = &Problem{code, msg, service.Exit(e) == 5}
	}
	return out
}
func flags() *flag.FlagSet {
	f := flag.NewFlagSet("", flag.ContinueOnError)
	f.SetOutput(io.Discard)
	return f
}
func Parse(args []string) (r service.Request, err error) {
	bad := func() (service.Request, error) { return service.Request{}, core.Invalid }
	if len(args) == 0 {
		return bad()
	}
	r.Op = args[0]
	args = args[1:]
	f := flags()
	var useDefault bool
	switch r.Op {
	case "status":
	case "agents", "plugins":
		if len(args) == 0 {
			if r.Op == "agents" {
				return r, nil
			}
			return bad()
		}
		if r.Op == "plugins" && args[0] == "list" && len(args) == 1 {
			return r, nil
		}
		if len(args) < 2 || args[1] == "" {
			return bad()
		}
		switch r.Op + " " + args[0] {
		case "plugins trust", "plugins inspect":
			r.Path = args[1]
			if args[0] == "trust" {
				f.StringVar(&r.Fingerprint, "fingerprint", "", "")
			}
		case "agents enable", "agents disable", "plugins revoke":
			r.ID = args[1]
			if args[0] == "enable" {
				f.BoolVar(&useDefault, "default", false, "")
				f.BoolVar(&r.AllowShared, "allow-shared-root", false, "")
				f.Func("root", "", func(v string) error { r.Paths = append(r.Paths, v); return nil })
			}
		default:
			return bad()
		}
		r.Op = args[0]
		args = args[2:]
	case "rescan":
		f.StringVar(&r.ID, "agent", "", "")
		f.StringVar(&r.Root, "root-id", "", "")
		f.BoolVar(&r.Replay, "replay", false, "")
	case "overview", "recent":
		v := &r.Filter
		if r.Op == "recent" {
			if len(args) == 0 || args[0] != "events" {
				return bad()
			}
			args = args[1:]
			f.IntVar(&v.Limit, "limit", 50, "")
			f.StringVar(&v.Cursor, "cursor", "", "")
		} else {
			f.StringVar(&v.Group, "group-by", "", "")
		}
		f.StringVar(&v.Agent, "agent", "", "")
		f.StringVar(&v.Model, "model", "", "")
		f.StringVar(&v.Project, "project", "", "")
		f.StringVar(&v.From, "from", "", "")
		f.StringVar(&v.To, "to", "", "")
	default:
		return bad()
	}
	if f.Parse(args) != nil || f.NArg() != 0 {
		return bad()
	}
	f.Visit(func(x *flag.Flag) {
		if x.Value.String() == "" && x.Name != "root" {
			err = core.Invalid
		}
	})
	if useDefault {
		if len(r.Paths) != 0 {
			return bad()
		}
		r.Op = "enable-default"
	}
	if err != nil || r.Op == "trust" && !core.Digest(r.Fingerprint) || r.Op == "recent" && r.Filter.Limit < 1 || r.Op == "enable" && len(r.Paths) == 0 || r.Op == "rescan" && r.ID == "" && (r.Replay || r.Root != "") {
		return bad()
	}
	return r, nil
}

type Desktop func(*service.Service) error

func Run(ctx context.Context, args []string, out, stderr io.Writer, registry agent.Registry, desktop Desktop, now func() time.Time) int {
	global := flags()
	var work string
	var machine, help, version bool
	global.StringVar(&work, "workspace", "", "")
	global.BoolVar(&machine, "json", false, "")
	global.BoolVar(&help, "help", false, "")
	global.BoolVar(&version, "version", false, "")
	e := global.Parse(args)
	var data any
	if e != nil {
		e = core.Invalid
	} else if help || version {
		data = Usage
		if version {
			data = service.Version
		}
	} else {
		w, h, err := platform.Paths(work)
		e = err
		s := &service.Service{Config: config.Store{Work: w, Host: h}, Registry: registry, Now: now}
		if e == nil && global.NArg() == 0 && !machine {
			if desktop == nil {
				e = core.Code("DESKTOP_UNAVAILABLE")
			} else {
				e = desktop(s)
				if e == nil {
					return 0
				}
			}
		} else if e == nil {
			var req service.Request
			req, e = Parse(global.Args())
			if e == nil {
				data, e = s.Do(ctx, req)
			}
		}
	}
	env := Wrap(data, e)
	if machine {
		if json.NewEncoder(out).Encode(env) != nil {
			return 1
		}
	} else {
		if env.Error != nil {
			fmt.Fprintln(stderr, env.Error.Code, env.Error.Message)
		}
		if str, ok := data.(string); ok {
			fmt.Fprintln(out, strings.TrimSpace(str))
		} else if data != nil {
			enc := json.NewEncoder(out)
			enc.SetIndent("", "  ")
			enc.Encode(data)
		}
	}
	return service.Exit(e)
}
