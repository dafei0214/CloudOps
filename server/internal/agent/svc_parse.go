package agent

import (
	"regexp"
	"strings"
)

type svcInfo struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	Active      string `json:"active"`  // active / inactive / failed / running / stopped
	Sub         string `json:"sub"`     // running / exited / dead …
	Enabled     string `json:"enabled"` // enabled / disabled / static / auto / manual …
}

var svcName = regexp.MustCompile(`^[A-Za-z0-9@._:-]{1,128}$`)

// parseSystemctlUnits parses `systemctl list-units --type=service --all --no-legend --plain`.
func parseSystemctlUnits(out string) []svcInfo {
	list := []svcInfo{}
	for _, line := range strings.Split(out, "\n") {
		f := strings.Fields(line)
		if len(f) < 4 || !strings.HasSuffix(f[0], ".service") {
			continue
		}
		if f[1] == "not-found" {
			continue
		}
		list = append(list, svcInfo{Name: strings.TrimSuffix(f[0], ".service"), Active: f[2], Sub: f[3],
			Description: strings.Join(f[4:], " ")})
	}
	return list
}

// parseUnitFiles parses `systemctl list-unit-files --type=service --no-legend` into unit → state.
func parseUnitFiles(out string) map[string]string {
	m := map[string]string{}
	for _, line := range strings.Split(out, "\n") {
		f := strings.Fields(line)
		if len(f) < 2 || !strings.HasSuffix(f[0], ".service") || strings.Contains(f[0], "@.") {
			continue
		}
		m[strings.TrimSuffix(f[0], ".service")] = f[1]
	}
	return m
}

func mergeServices(units []svcInfo, files map[string]string) []svcInfo {
	seen := map[string]bool{}
	for i := range units {
		seen[units[i].Name] = true
		if st, ok := files[units[i].Name]; ok {
			units[i].Enabled = st
		}
	}
	for name, st := range files { // installed but never loaded since boot
		if !seen[name] && st != "masked" {
			units = append(units, svcInfo{Name: name, Active: "inactive", Sub: "dead", Enabled: st})
		}
	}
	return units
}
