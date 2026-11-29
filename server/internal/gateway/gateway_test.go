package gateway

import (
	"bufio"
	"strings"
	"testing"
)

func TestClassifyCommand(t *testing.T) {
	cases := map[string]string{
		"ls -la":                           "normal",
		"rm -rf /":                         "blocked",
		"sudo rm -rf / --no-preserve-root": "blocked",
		"rm -rf /*":                        "blocked",
		"mkfs.ext4 /dev/vdb":               "blocked",
		"dd if=/dev/zero of=/dev/vda":      "blocked",
		"rm -rf /tmp/build":                "high",
		"systemctl stop nginx":             "high",
		"reboot":                           "high",
		"shutdown -h now":                  "blocked",
		"echo hello":                       "normal",
	}
	for in, want := range cases {
		if got := ClassifyCommand(in); got != want {
			t.Errorf("%q: got %s want %s", in, got, want)
		}
	}
}

func TestGuacInstructionRoundTrip(t *testing.T) {
	enc := encodeInstr("connect", "主机", "", "3389") + encodeInstr("ready", "$abc")
	r := bufio.NewReader(strings.NewReader(enc))
	raw, el, err := readInstr(r)
	if err != nil || el[0] != "connect" || el[1] != "主机" || el[2] != "" || el[3] != "3389" {
		t.Fatalf("%v %v", el, err)
	}
	if raw != "7.connect,2.主机,0.,4.3389;" {
		t.Fatalf("raw %q", raw)
	}
	_, el, _ = readInstr(r)
	if el[0] != "ready" || el[1] != "$abc" {
		t.Fatal(el)
	}
}

func TestBTSignature(t *testing.T) {
	// request_token = md5(request_time + md5(api_sk)) per the BT API doc
	if md5hex("1700000000"+md5hex("key")) != md5hex("1700000000"+"3c6e0b8a9c15224a8228b9a98ca1531d") {
		t.Fatal("md5 helper mismatch")
	}
}
