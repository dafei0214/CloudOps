package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"net"
	"net/url"
	"runtime/debug"
	"time"

	"github.com/cloudops/cloudops/internal/proto"
)

// opFunc implements one management operation. Arguments arrive as raw JSON;
// the returned value is marshalled into the OpResult.
type opFunc func(a *Agent, args json.RawMessage) (any, error)

// ops is the operation table (BT-style server management through the agent).
// Platform-specific handlers live in *_unix.go / *_windows.go.
var ops = map[string]opFunc{
	"fs.list":     opFsList,
	"fs.read":     opFsRead,
	"fs.write":    opFsWrite,
	"fs.mkdir":    opFsMkdir,
	"fs.touch":    opFsTouch,
	"fs.rename":   opFsRename,
	"fs.delete":   opFsDelete,
	"fs.chmod":    opFsChmod,
	"fs.compress": opFsCompress,
	"fs.extract":  opFsExtract,

	"proc.list": opProcList,
	"proc.kill": opProcKill,

	"svc.list":   opSvcList,
	"svc.action": opSvcAction,

	"docker.ps":     opDockerPs,
	"docker.action": opDockerAction,
	"docker.logs":   opDockerLogs,

	"sec.logins": opLogins,
	"fw.status":  opFwStatus,
	"fw.rule":    opFwRule,

	"task.backup_dir":   opBackupDir,
	"task.backup_mysql": opBackupMySQL,
	"task.url":          opURLCheck,

	"agent.upgrade": opUpgrade,
	"watch.check":   opWatchCheck,
}

func (a *Agent) runOp(id string, op proto.Op) {
	res := proto.OpResult{}
	f := ops[op.Name]
	if f == nil {
		res.Error = "agent 不支持该操作: " + op.Name
	} else {
		v, err := func() (v any, err error) {
			defer func() {
				if r := recover(); r != nil {
					log.Printf("op %s panic: %v\n%s", op.Name, r, debug.Stack())
					err = fmt.Errorf("内部错误: %v", r)
				}
			}()
			return f(a, op.Args)
		}()
		if err != nil {
			res.Error = err.Error()
		} else if res.Data, err = json.Marshal(v); err != nil {
			res.Error = err.Error()
		}
	}
	if err := a.send(proto.TypeOpResult, id, res); err != nil {
		log.Printf("op %s: reply failed: %v", op.Name, err)
	}
}

func bind(raw json.RawMessage, v any) error {
	if len(raw) == 0 {
		return nil
	}
	if err := json.Unmarshal(raw, v); err != nil {
		return fmt.Errorf("参数错误: %w", err)
	}
	return nil
}

// platformAddrs resolves the platform host this agent reports to; firewall
// rules must never block it.
func platformAddrs(a *Agent) []string {
	u, err := url.Parse(a.cfg.Server)
	if err != nil || u.Hostname() == "" {
		return nil
	}
	if ip := net.ParseIP(u.Hostname()); ip != nil {
		return []string{ip.String()}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	ips, err := net.DefaultResolver.LookupIPAddr(ctx, u.Hostname())
	if err != nil {
		return nil
	}
	out := []string{}
	for _, ip := range ips {
		out = append(out, ip.IP.String())
	}
	return out
}
