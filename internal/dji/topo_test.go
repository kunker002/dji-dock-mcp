package dji

import (
	"encoding/json"
	"testing"
)

func TestUpdateTopoStringDomain(t *testing.T) {
	raw := `{"domain":"3","type":119,"sub_type":0,"sub_devices":[{"sn":"D1","domain":"0","type":"91","sub_type":0,"index":"A"}]}`
	var u UpdateTopo
	if err := json.Unmarshal([]byte(raw), &u); err != nil {
		t.Fatal(err)
	}
	if u.Domain != 3 || u.Type != 119 || len(u.SubDevices) != 1 || u.SubDevices[0].Type != 91 {
		t.Fatalf("unexpected %+v", u)
	}
}
