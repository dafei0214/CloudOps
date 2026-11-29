package gateway

import (
	"crypto/md5"
	"crypto/tls"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// BTClient talks to a BT (宝塔) panel API.
//
// Signature (official API doc): request_time = unix ts,
// request_token = md5(request_time + md5(api_sk)). The panel must whitelist
// the CloudOps server IP under 面板设置 → API 接口.
type BTClient struct {
	PanelURL string // e.g. https://1.2.3.4:8888 (no security entry path needed for API)
	APIKey   string
	http     *http.Client
}

func NewBTClient(panelURL, apiKey string) *BTClient {
	return &BTClient{
		PanelURL: strings.TrimRight(panelURL, "/"), APIKey: apiKey,
		http: &http.Client{Timeout: 15 * time.Second, Transport: &http.Transport{
			// Panels usually run self-signed certificates.
			TLSClientConfig: &tls.Config{InsecureSkipVerify: true},
		}},
	}
}

func md5hex(s string) string {
	h := md5.Sum([]byte(s))
	return hex.EncodeToString(h[:])
}

func (c *BTClient) Call(path string, params url.Values) (map[string]any, error) {
	if params == nil {
		params = url.Values{}
	}
	now := strconv.FormatInt(time.Now().Unix(), 10)
	params.Set("request_time", now)
	params.Set("request_token", md5hex(now+md5hex(c.APIKey)))
	resp, err := c.http.PostForm(c.PanelURL+path, params)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	var out map[string]any
	if err := json.Unmarshal(body, &out); err != nil {
		// some endpoints return arrays / strings; wrap them
		var anyv any
		if json.Unmarshal(body, &anyv) == nil {
			return map[string]any{"data": anyv}, nil
		}
		return nil, fmt.Errorf("unexpected BT response (%d): %.200s", resp.StatusCode, string(body))
	}
	if st, ok := out["status"].(bool); ok && !st {
		return out, fmt.Errorf("BT API error: %v", out["msg"])
	}
	return out, nil
}

// SystemTotal is a cheap call used to test the API key.
func (c *BTClient) SystemTotal() (map[string]any, error) {
	return c.Call("/system?action=GetSystemTotal", nil)
}

// TempLoginURL creates a one-time temporary login (安全设置 → 临时访问授权,
// valid 1h, invalid after use) and returns the URL that logs the browser in.
//
// The endpoint name differs between panel versions; we try the known ones.
// Verify against your panel with DevTools if both fail, then add it here.
func (c *BTClient) TempLoginURL() (string, error) {
	candidates := []string{"/config?action=set_temp_login"}
	var lastErr error
	for _, p := range candidates {
		out, err := c.Call(p, nil)
		if err != nil {
			lastErr = err
			continue
		}
		tok := ""
		for _, k := range []string{"token", "tmp_token", "msg"} {
			if v, ok := out[k].(string); ok && len(v) >= 16 && !strings.Contains(v, " ") {
				tok = v
				break
			}
		}
		if tok == "" {
			lastErr = fmt.Errorf("no token in response: %v", out)
			continue
		}
		return c.PanelURL + "/login?tmp_token=" + url.QueryEscape(tok), nil
	}
	if lastErr == nil {
		lastErr = errors.New("temp login not supported")
	}
	return "", lastErr
}
