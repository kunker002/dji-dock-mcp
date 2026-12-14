package service

import "testing"

func TestBuildCameraCommand(t *testing.T) {
	h := func() (float64, error) { return 120, nil }
	cases := []struct {
		in     CameraInput
		method string
		check  func(map[string]any) bool
	}{
		{CameraInput{Action: "gimbal_reset", ResetMode: "down"}, "gimbal_reset", func(d map[string]any) bool { return d["reset_mode"] == 1 }},
		{CameraInput{Action: "recenter"}, "gimbal_reset", func(d map[string]any) bool { return d["reset_mode"] == 0 }},
		{CameraInput{Action: "nudge", Direction: "up"}, "camera_aim", func(d map[string]any) bool {
			return d["y"].(float64) < 0.5 && d["x"] == 0.5 && d["camera_type"] == "wide"
		}},
		{CameraInput{Action: "mode", Mode: "video"}, "camera_mode_switch", func(d map[string]any) bool { return d["camera_mode"] == 1 }},
		{CameraInput{Action: "zoom", ZoomFactor: 10}, "camera_focal_length_set", func(d map[string]any) bool { return d["camera_type"] == "zoom" }},
		{CameraInput{Action: "look_at", Latitude: 22.5, Longitude: 113.9}, "camera_look_at", func(d map[string]any) bool { return d["height"] == 120.0 }},
		{CameraInput{Action: "split", Enable: true}, "camera_screen_split", func(d map[string]any) bool { return d["enable"] == true }},
	}
	for _, c := range cases {
		m, d, err := buildCameraCommand(c.in, "89-0-0", h)
		if err != nil || m != c.method || d["payload_index"] != "89-0-0" || !c.check(d) {
			t.Errorf("%+v => %s %v %v", c.in, m, d, err)
		}
	}
	for _, bad := range []CameraInput{{Action: "zoom", ZoomFactor: 300}, {Action: "zoom", CameraType: "ir", ZoomFactor: 30}, {Action: "nudge", Direction: "x"}, {Action: "mode", Mode: "x"}, {Action: "nope"}} {
		if _, _, err := buildCameraCommand(bad, "89-0-0", h); err == nil {
			t.Errorf("expected error for %+v", bad)
		}
	}
}
