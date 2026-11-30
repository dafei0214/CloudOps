package agent

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"sort"
	"time"

	"github.com/shirou/gopsutil/v4/process"
)

type procInfo struct {
	PID     int32   `json:"pid"`
	PPID    int32   `json:"ppid"`
	Name    string  `json:"name"`
	User    string  `json:"user"`
	Status  string  `json:"status"`
	CPU     float64 `json:"cpu"` // % of one core, like top
	Mem     float32 `json:"mem"` // % of RAM
	RSS     uint64  `json:"rss"`
	Threads int32   `json:"threads"`
	Started int64   `json:"started"`
	Cmd     string  `json:"cmd"`
}

// opProcList samples CPU times twice, 500 ms apart, so CPU% reflects current
// load rather than the average since the process started.
func opProcList(a *Agent, raw json.RawMessage) (any, error) {
	ps, err := process.Processes()
	if err != nil {
		return nil, err
	}
	t0 := map[int32]float64{}
	for _, p := range ps {
		if t, err := p.Times(); err == nil {
			t0[p.Pid] = t.User + t.System
		}
	}
	start := time.Now()
	time.Sleep(500 * time.Millisecond)
	elapsed := time.Since(start).Seconds()
	out := make([]procInfo, 0, len(ps))
	for _, p := range ps {
		pi := procInfo{PID: p.Pid}
		if t, err := p.Times(); err == nil {
			if prev, ok := t0[p.Pid]; ok {
				pi.CPU = round1((t.User + t.System - prev) / elapsed * 100)
			}
		}
		pi.Name, _ = p.Name()
		if pi.Name == "" {
			continue // exited meanwhile
		}
		pi.PPID, _ = p.Ppid()
		pi.User, _ = p.Username()
		if st, err := p.Status(); err == nil && len(st) > 0 {
			pi.Status = st[0]
		}
		pi.Mem, _ = p.MemoryPercent()
		if mi, err := p.MemoryInfo(); err == nil {
			pi.RSS = mi.RSS
		}
		pi.Threads, _ = p.NumThreads()
		if ct, err := p.CreateTime(); err == nil {
			pi.Started = ct / 1000
		}
		if cmd, err := p.Cmdline(); err == nil {
			if len(cmd) > 400 {
				cmd = cmd[:400] + "…"
			}
			pi.Cmd = cmd
		}
		out = append(out, pi)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].CPU == out[j].CPU {
			return out[i].Mem > out[j].Mem
		}
		return out[i].CPU > out[j].CPU
	})
	return map[string]any{"processes": out, "count": len(out)}, nil
}

func opProcKill(a *Agent, raw json.RawMessage) (any, error) {
	var req struct {
		PID   int32 `json:"pid"`
		Force bool  `json:"force"`
	}
	if err := bind(raw, &req); err != nil {
		return nil, err
	}
	if req.PID <= 4 { // 0/1 on Linux, System(4) on Windows
		return nil, errors.New("拒绝结束系统核心进程")
	}
	if int(req.PID) == os.Getpid() || int(req.PID) == os.Getppid() {
		return nil, errors.New("拒绝结束 Agent 自身")
	}
	p, err := process.NewProcess(req.PID)
	if err != nil {
		return nil, fmt.Errorf("进程 %d 不存在", req.PID)
	}
	name, _ := p.Name()
	if req.Force {
		err = p.Kill()
	} else {
		err = p.Terminate()
	}
	return map[string]any{"pid": req.PID, "name": name}, err
}
