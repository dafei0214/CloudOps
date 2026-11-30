//go:build windows

package agent

import (
	"encoding/json"
	"encoding/xml"
	"fmt"
	"strconv"
	"strings"
	"time"
)

type winEvent struct {
	System struct {
		EventID     int `xml:"EventID"`
		TimeCreated struct {
			SystemTime string `xml:"SystemTime,attr"`
		} `xml:"TimeCreated"`
	} `xml:"System"`
	Data []struct {
		Name  string `xml:"Name,attr"`
		Value string `xml:",chardata"`
	} `xml:"EventData>Data"`
}

func (e winEvent) get(name string) string {
	for _, d := range e.Data {
		if d.Name == name {
			return strings.TrimSpace(d.Value)
		}
	}
	return ""
}

// parseWinLogonXML parses `wevtutil qe Security /f:xml` output (a sequence of
// <Event> elements with no common root). 4624 type 10 = RDP logon success,
// 4625 = failed logon.
func parseWinLogonXML(out string) []loginEvent {
	dec := xml.NewDecoder(strings.NewReader("<Events>" + out + "</Events>"))
	var root struct {
		Events []winEvent `xml:"Event"`
	}
	events := []loginEvent{}
	if err := dec.Decode(&root); err != nil {
		return events
	}
	for _, e := range root.Events {
		ip := e.get("IpAddress")
		if ip == "" || ip == "-" || ip == "127.0.0.1" || ip == "::1" {
			continue
		}
		t, _ := time.Parse(time.RFC3339Nano, e.System.TimeCreated.SystemTime)
		lt := e.get("LogonType")
		method := map[string]string{"10": "rdp", "3": "network", "2": "interactive", "7": "unlock", "8": "network-cleartext"}[lt]
		if method == "" {
			method = "type" + lt
		}
		port, _ := strconv.Atoi(e.get("IpPort"))
		switch e.System.EventID {
		case 4624:
			if lt != "10" {
				continue // network logons (SMB, etc.) are too noisy to list
			}
			events = append(events, loginEvent{Time: t.Unix(), User: e.get("TargetUserName"), IP: ip, Port: port, Method: method, OK: true})
		case 4625:
			events = append(events, loginEvent{Time: t.Unix(), User: e.get("TargetUserName"), IP: ip, Port: port, Method: method})
		}
	}
	return events
}

func opLogins(a *Agent, raw json.RawMessage) (any, error) {
	var req struct {
		Days  int `json:"days"`
		Limit int `json:"limit"`
	}
	if err := bind(raw, &req); err != nil {
		return nil, err
	}
	if req.Days <= 0 || req.Days > 90 {
		req.Days = 7
	}
	if req.Limit <= 0 || req.Limit > 2000 {
		req.Limit = 500
	}
	since := time.Now().AddDate(0, 0, -req.Days)
	q := fmt.Sprintf("*[System[(EventID=4624 or EventID=4625) and TimeCreated[timediff(@SystemTime) <= %d]]]", int64(req.Days)*86400000)
	out, err := runCmd(90*time.Second, "wevtutil", "qe", "Security", "/q:"+q, "/c:5000", "/rd:true", "/f:xml")
	if err != nil {
		return nil, fmt.Errorf("读取安全日志失败: %w", err)
	}
	return summarize("Windows 安全日志 (4624/4625)", parseWinLogonXML(out), since, req.Limit), nil
}
