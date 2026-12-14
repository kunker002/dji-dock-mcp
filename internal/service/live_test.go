package service

import (
	"testing"

	"github.com/kunker002/dji-dock-mcp/internal/settings"
)

func TestStreamName(t *testing.T) {
	if got := StreamName("1581F5BKD225D00B0N2R", "39-0-7"); got != "1581F5BKD225D00B0N2R_39-0-7" {
		t.Fatalf("got %q", got)
	}
	if got := StreamName("a/b", "c d"); got != "a_b_c_d" {
		t.Fatalf("got %q", got)
	}
}

func TestPushAndPlayURLs(t *testing.T) {
	c := settings.Defaults().Live
	c.PushTemplate = "rtmp://srs:1935/live/{gateway}/{stream}?v={video}"
	u, err := PushURL(c, "DOCK", "DRONE", "81-0-0", "normal-0")
	if err != nil || u != "rtmp://srs:1935/live/DOCK/DRONE_81-0-0?v=normal-0" {
		t.Fatalf("push = %q, %v", u, err)
	}
	p := PlayURLs(c, "DOCK", "DRONE", "81-0-0", "normal-0")
	if p["flv"] != "http://127.0.0.1:8088/live/DRONE_81-0-0.flv" {
		t.Fatalf("flv = %q", p["flv"])
	}

	c.URLType = 3
	if _, err := PushURL(c, "D", "S", "1", "n"); err == nil {
		t.Fatal("expected error for incomplete GB28181 config")
	}
	c.GBServerIP, c.GBServerPort, c.GBServerID, c.GBAgentID, c.GBAgentPwd, c.GBLocalPort, c.GBChannel = "10.0.0.1", "5060", "34020000002000000001", "34020000001320000001", "pw", "7060", "34020000001320000002"
	u, _ = PushURL(c, "D", "S", "1", "n")
	want := "serverIP=10.0.0.1&serverPort=5060&serverID=34020000002000000001&agentID=34020000001320000001&agentPassword=pw&localPort=7060&channel=34020000001320000002"
	if u != want {
		t.Fatalf("gb = %q", u)
	}
}
