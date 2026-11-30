package agent

import (
	"net"
	"os"
	"runtime"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/cloudops/cloudops/internal/proto"
	"github.com/shirou/gopsutil/v4/cpu"
	"github.com/shirou/gopsutil/v4/disk"
	"github.com/shirou/gopsutil/v4/host"
	"github.com/shirou/gopsutil/v4/load"
	"github.com/shirou/gopsutil/v4/mem"
	gnet "github.com/shirou/gopsutil/v4/net"
	"github.com/shirou/gopsutil/v4/process"
)

func HostInformation() proto.HostInfo {
	hi := proto.HostInfo{OS: runtime.GOOS, Arch: runtime.GOARCH, Agent: proto.Version, Desktop: DesktopSupported()}
	if h, err := host.Info(); err == nil {
		hi.Hostname, hi.Platform, hi.Version, hi.Kernel = h.Hostname, h.Platform, h.PlatformVersion, h.KernelVersion
	}
	if hi.Hostname == "" {
		hi.Hostname, _ = os.Hostname()
	}
	if n, err := cpu.Counts(true); err == nil {
		hi.CPUCores = n
	}
	if ci, err := cpu.Info(); err == nil && len(ci) > 0 {
		hi.CPUModel = ci[0].ModelName
	}
	if vm, err := mem.VirtualMemory(); err == nil {
		hi.MemTotal = vm.Total
	}
	for _, d := range partitions() {
		if u, err := disk.Usage(d); err == nil {
			hi.DiskTotal += u.Total
		}
	}
	if addrs, err := net.InterfaceAddrs(); err == nil {
		for _, a := range addrs {
			if ipn, ok := a.(*net.IPNet); ok && !ipn.IP.IsLoopback() && ipn.IP.To4() != nil {
				hi.IPs = append(hi.IPs, ipn.IP.String())
			}
		}
	}
	return hi
}

var skipFS = map[string]bool{"tmpfs": true, "devtmpfs": true, "overlay": true, "squashfs": true, "proc": true, "sysfs": true,
	"cgroup": true, "cgroup2": true, "devpts": true, "mqueue": true, "autofs": true, "nsfs": true, "tracefs": true, "fuse.lxcfs": true}

func partitions() []string {
	ps, err := disk.Partitions(false)
	if err != nil {
		return nil
	}
	seen := map[string]bool{}
	out := []string{}
	for _, p := range ps {
		if skipFS[p.Fstype] || seen[p.Device] || strings.HasPrefix(p.Mountpoint, "/snap") || strings.HasPrefix(p.Mountpoint, "/boot/efi") {
			continue
		}
		seen[p.Device] = true
		out = append(out, p.Mountpoint)
	}
	return out
}

type Collector struct {
	services []string
	lastNet  *gnet.IOCountersStat
	lastDisk map[string]disk.IOCountersStat
	lastTS   time.Time

	pmu      sync.Mutex
	procs    []proto.Proc
	procTS   time.Time
	svc      []proto.ServiceState
	svcTS    time.Time
	procObjs map[int32]*process.Process
}

func NewCollector(services []string) *Collector {
	c := &Collector{services: services, procObjs: map[int32]*process.Process{}}
	_, _ = cpu.Percent(0, false) // prime
	return c
}

func (c *Collector) Collect() *proto.Metrics {
	now := time.Now()
	m := &proto.Metrics{TS: now.Unix()}
	if p, err := cpu.Percent(0, false); err == nil && len(p) > 0 {
		m.CPU = round1(p[0])
	}
	if l, err := load.Avg(); err == nil {
		m.Load1, m.Load5, m.Load15 = l.Load1, l.Load5, l.Load15
	}
	if vm, err := mem.VirtualMemory(); err == nil {
		m.MemUsed, m.MemTotal = vm.Used, vm.Total
	}
	if sw, err := mem.SwapMemory(); err == nil {
		m.SwapUsed, m.SwapTotal = sw.Used, sw.Total
	}
	for _, mp := range partitions() {
		if u, err := disk.Usage(mp); err == nil && u.Total > 0 {
			m.Disks = append(m.Disks, proto.DiskUsage{Mount: mp, Total: u.Total, Used: u.Used, Pct: round1(u.UsedPercent)})
		}
	}
	dt := now.Sub(c.lastTS).Seconds()
	if n, err := gnet.IOCounters(false); err == nil && len(n) > 0 {
		cur := n[0]
		m.NetInTot, m.NetOutTot = cur.BytesRecv, cur.BytesSent
		if c.lastNet != nil && dt > 0 && cur.BytesRecv >= c.lastNet.BytesRecv {
			m.NetIn = float64(cur.BytesRecv-c.lastNet.BytesRecv) / dt
			m.NetOut = float64(cur.BytesSent-c.lastNet.BytesSent) / dt
		}
		c.lastNet = &cur
	}
	if io, err := disk.IOCounters(); err == nil {
		if c.lastDisk != nil && dt > 0 {
			for k, v := range io {
				if p, ok := c.lastDisk[k]; ok && v.ReadBytes >= p.ReadBytes {
					m.DiskRead += float64(v.ReadBytes-p.ReadBytes) / dt
					m.DiskWrite += float64(v.WriteBytes-p.WriteBytes) / dt
				}
			}
		}
		c.lastDisk = io
	}
	c.lastTS = now
	m.TCPConn = tcpEstablished()
	if up, err := host.Uptime(); err == nil {
		m.Uptime = up
	}
	m.TopProcs, m.Procs = c.topProcs()
	m.Services = c.serviceStates()
	return m
}

// topProcs refreshes at most every 15s; per-process CPU% needs two samples.
func (c *Collector) topProcs() ([]proto.Proc, int) {
	c.pmu.Lock()
	defer c.pmu.Unlock()
	pids, _ := process.Pids() // cheap: count only
	count := len(pids)
	if time.Since(c.procTS) < 15*time.Second && c.procs != nil {
		return c.procs, count
	}
	ps, err := process.Processes()
	if err != nil {
		return c.procs, count
	}
	c.procTS = time.Now()
	alive := map[int32]*process.Process{}
	list := []proto.Proc{}
	for _, p := range ps {
		if old, ok := c.procObjs[p.Pid]; ok {
			p = old
		}
		alive[p.Pid] = p
		cpuPct, err := p.Percent(0)
		if err != nil {
			continue
		}
		name, _ := p.Name()
		memPct, _ := p.MemoryPercent()
		user, _ := p.Username()
		list = append(list, proto.Proc{PID: p.Pid, Name: name, CPU: round1(cpuPct), Mem: memPct, User: user})
	}
	c.procObjs = alive
	sort.Slice(list, func(i, j int) bool {
		if list[i].CPU == list[j].CPU {
			return list[i].Mem > list[j].Mem
		}
		return list[i].CPU > list[j].CPU
	})
	if len(list) > 10 {
		list = list[:10]
	}
	c.procs = list
	return list, count
}

func (c *Collector) serviceStates() []proto.ServiceState {
	c.pmu.Lock()
	defer c.pmu.Unlock()
	if time.Since(c.svcTS) < 30*time.Second && c.svc != nil {
		return c.svc
	}
	c.svcTS = time.Now()
	c.svc = queryServices(c.services)
	return c.svc
}

// tcpEstablished counts established TCP connections. On Linux it reads the
// kernel counter (/proc/net/snmp CurrEstab), which is O(1); enumerating
// connections walks every process's file descriptors and is expensive on
// busy hosts. Elsewhere (Windows: GetExtendedTcpTable) enumeration is cheap.
func tcpEstablished() int {
	if pc, err := gnet.ProtoCounters([]string{"tcp"}); err == nil && len(pc) > 0 {
		if v, ok := pc[0].Stats["CurrEstab"]; ok {
			return int(v)
		}
	}
	n := 0
	if conns, err := gnet.ConnectionsWithoutUids("tcp"); err == nil {
		for _, cn := range conns {
			if cn.Status == "ESTABLISHED" {
				n++
			}
		}
	}
	return n
}

func round1(f float64) float64 { return float64(int(f*10+0.5)) / 10 }
