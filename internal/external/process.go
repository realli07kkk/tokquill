package external

import (
	"bufio"
	"context"
	"encoding/json"
	"github.com/realli07kkk/tokquill/internal/agent"
	"github.com/realli07kkk/tokquill/internal/core"
	"github.com/realli07kkk/tokquill/internal/platform"
	"github.com/realli07kkk/tokquill/internal/protocol"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"time"
)

const timeout core.Code = "PLUGIN_TIMEOUT"
const exited core.Code = "PLUGIN_EXIT"

type packet struct {
	f     protocol.Frame
	err   error
	extra bool
}

func (p Package) Scan(ctx context.Context, r core.Root, s agent.Sink) error {
	check, e := inspect(filepath.Dir(p.path), protocol.DecodeInstalledManifest)
	if e != nil || check.Fingerprint != p.Fingerprint || (p.Signature != "" && check.Signature != p.Signature) {
		return core.Untrusted
	}
	return p.run(ctx, r, s, 5*time.Second, 30*time.Second)
}
func (p Package) run(parent context.Context, r core.Root, s agent.Sink, handshake, idle time.Duration) error {
	ctx, cancel := context.WithTimeout(parent, 15*time.Minute)
	defer cancel()
	dir, e := os.MkdirTemp("", "tokquill-")
	if e != nil {
		return exited
	}
	defer os.RemoveAll(dir)
	cmd := exec.Command(p.path)
	cmd.Dir = dir
	cmd.Env = []string{}
	if runtime.GOOS == "windows" {
		cmd.Env = []string{"SystemRoot=" + os.Getenv("SystemRoot")}
	}
	stdin, in, e := os.Pipe()
	if e != nil {
		return exited
	}
	defer stdin.Close()
	defer in.Close()
	out, stdout, e := os.Pipe()
	if e != nil {
		return exited
	}
	defer out.Close()
	defer stdout.Close()
	errout, stderr, e := os.Pipe()
	if e != nil {
		return exited
	}
	defer errout.Close()
	defer stderr.Close()
	cmd.Stdin, cmd.Stdout, cmd.Stderr = stdin, stdout, stderr
	kill, e := platform.Start(cmd)
	if e != nil {
		return exited
	}
	stdin.Close()
	stdout.Close()
	stderr.Close()
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	defer func() {
		in.Close()
		cancel()
		select {
		case <-done:
			kill()
		case <-time.After(2 * time.Second):
			kill()
			cmd.Process.Kill()
			<-done
		}
	}()
	frames := make(chan packet)
	go func() {
		rd := bufio.NewReaderSize(out, 1<<20)
		for {
			line, e := rd.ReadSlice(10)
			var f protocol.Frame
			if e == nil {
				f, e = protocol.DecodeFrame(line[:len(line)-1])
			} else if e != io.EOF || len(line) != 0 {
				e = core.Protocol
			}
			select {
			case frames <- packet{f, e, rd.Buffered() > 0}:
			case <-ctx.Done():
				return
			}
			if e != nil {
				return
			}
		}
	}()
	stderrDone := make(chan struct{})
	go func() {
		defer close(stderrDone)
		n, _ := io.Copy(io.Discard, io.LimitReader(errout, 1<<20+1))
		if n > 1<<20 {
			cancel()
		}
	}()
	stopped := func() error {
		if parent.Err() != nil {
			return core.Code("CANCELLED")
		}
		if ctx.Err() == context.DeadlineExceeded {
			return timeout
		}
		return core.Code("RESOURCE_LIMIT")
	}
	type writeReq struct {
		msg map[string]any
		err chan error
	}
	writes := make(chan writeReq)
	go func() {
		enc := json.NewEncoder(in)
		for req := range writes {
			req.err <- enc.Encode(req.msg)
		}
	}()
	defer close(writes)
	sendTimer := time.NewTimer(handshake)
	if !sendTimer.Stop() {
		<-sendTimer.C
	}
	defer sendTimer.Stop()
	send := func(m map[string]any) error {
		m["v"] = 1
		ch := make(chan error, 1)
		sendTimer.Reset(handshake)
		select {
		case <-ctx.Done():
			if !sendTimer.Stop() {
				select {
				case <-sendTimer.C:
				default:
				}
			}
			return stopped()
		case <-sendTimer.C:
			return timeout
		case writes <- writeReq{msg: m, err: ch}:
		}
		select {
		case <-ctx.Done():
			if !sendTimer.Stop() {
				select {
				case <-sendTimer.C:
				default:
				}
			}
			return stopped()
		case <-sendTimer.C:
			return timeout
		case e := <-ch:
			if !sendTimer.Stop() {
				select {
				case <-sendTimer.C:
				default:
				}
			}
			if e != nil {
				return exited
			}
			return nil
		}
	}
	if e = send(map[string]any{"type": "start", "agent_id": p.ID, "root": r.Path}); e != nil {
		return e
	}
	ready, opened, finished := false, false, false
	waitTimer := time.NewTimer(handshake)
	if !waitTimer.Stop() {
		<-waitTimer.C
	}
	defer waitTimer.Stop()
	for {
		wait := idle
		if !ready {
			wait = handshake
		}
		if finished {
			wait = 2 * time.Second
		}
		waitTimer.Reset(wait)
		var pkt packet
		select {
		case <-ctx.Done():
			return stopped()
		case <-waitTimer.C:
			return timeout
		case pkt = <-frames:
			if !waitTimer.Stop() {
				select {
				case <-waitTimer.C:
				default:
				}
			}
		}
		if finished {
			if pkt.err != io.EOF {
				return core.Protocol
			}
			select {
			case <-ctx.Done():
				return stopped()
			case <-time.After(2 * time.Second):
				return timeout
			case e := <-done:
				done <- e
				if e != nil {
					return exited
				}
			}
			select {
			case <-stderrDone:
				if ctx.Err() != nil {
					return stopped()
				}
				return nil
			case <-time.After(2 * time.Second):
				return timeout
			}
		}
		if pkt.err != nil {
			return core.Protocol
		}
		f := pkt.f
		if f.Type == "error" {
			return core.Code(f.Code)
		}
		if !ready {
			if f.Type != "ready" || f.Descriptor != p.Descriptor() {
				return core.Protocol
			}
			ready = true
			continue
		}
		switch f.Type {
		case "source":
			if opened || pkt.extra {
				return core.Protocol
			}
			cp, e := s.Open(f.Source)
			if e != nil {
				return e
			}
			opened = true
			if e = send(map[string]any{"type": "resume", "rev": cp.Rev, "cursor": cp.Cursor}); e != nil {
				return e
			}
		case "batch":
			if !opened || pkt.extra {
				return core.Protocol
			}
			cp, e := s.Commit(f.Batch)
			if e != nil {
				return e
			}
			if e = send(map[string]any{"type": "commit", "rev": cp.Rev}); e != nil {
				return e
			}
		case "end_source":
			if !opened {
				return core.Protocol
			}
			if e = s.End(); e != nil {
				return e
			}
			opened = false
		case "finish":
			if opened {
				return core.Protocol
			}
			finished = true
			in.Close()
		default:
			return core.Protocol
		}
	}
}
