package service

import (
	"testing"

	"github.com/kunker002/dji-dock-mcp/internal/settings"
)

func TestOrgAccepted(t *testing.T) {
	p := settings.Platform{WorkspaceID: "e3dea0f5-37f2-4d79-ae58-490af3228069", AutoBind: true}
	cases := []struct {
		name      string
		p         settings.Platform
		org, code string
		want      bool
	}{
		{"auto bind, any org", p, "my-own-org", "", true},
		{"case and spaces ignored", func() settings.Platform { q := p; q.StrictOrganization = true; return q }(), " E3DEA0F5-37F2-4D79-AE58-490AF3228069 ", "", true},
		{"strict mismatch", func() settings.Platform { q := p; q.StrictOrganization = true; return q }(), "other", "", false},
		{"code required", func() settings.Platform { q := p; q.DeviceBindingCode = "abc"; return q }(), "x", "zzz", false},
		{"code ok", func() settings.Platform { q := p; q.DeviceBindingCode = "abc"; return q }(), "x", "ABC", true},
		{"no autobind no code needs org", func() settings.Platform { q := p; q.AutoBind = false; return q }(), "x", "", false},
	}
	for _, c := range cases {
		if got, _ := orgAccepted(c.p, c.org, c.code); got != c.want {
			t.Errorf("%s: got %v", c.name, got)
		}
	}
}
