package service

import (
	"context"
	"fmt"
	"regexp"
	"sort"
	"strings"

	"github.com/kunker002/dji-dock-mcp/internal/dji"
)

// Payload is a camera/gimbal mounted on the aircraft of a dock.
type Payload struct {
	PayloadIndex string         `json:"payload_index"` // {type}-{sub_type}-{gimbal_index}, e.g. 89-0-0
	DroneSN      string         `json:"drone_sn"`
	Camera       map[string]any `json:"camera,omitempty"` // OSD cameras[] entry: camera_mode, recording_state, zoom_factor ...
	Gimbal       map[string]any `json:"gimbal,omitempty"` // OSD {payload_index}: gimbal_pitch, gimbal_yaw ...
}

var payloadKey = regexp.MustCompile(`^\d+-\d+-\d+$`)

// droneOf returns the aircraft currently attached to the dock.
func (s *Service) droneOf(gw string) string {
	devs, _ := s.St.ListDevices()
	for _, d := range devs {
		if d.GatewaySN == gw && d.SN != gw && d.Domain == dji.DomainDrone {
			return d.SN
		}
	}
	return ""
}

// Payloads lists the aircraft payloads (cameras) of a dock, from aircraft OSD and live capacity.
func (s *Service) Payloads(dockRef string) ([]Payload, error) {
	gw, _, err := s.dockOf(dockRef)
	if err != nil {
		return nil, err
	}
	drone := s.droneOf(gw)
	found := map[string]*Payload{}
	get := func(idx string) *Payload {
		if p := found[idx]; p != nil {
			return p
		}
		p := &Payload{PayloadIndex: idx, DroneSN: drone}
		found[idx] = p
		return p
	}
	if drone != "" {
		s.mu.RLock()
		var osd map[string]any
		if r := s.rt[drone]; r != nil {
			osd = cloneMap(r.osd)
		}
		s.mu.RUnlock()
		if cams, ok := osd["cameras"].([]any); ok {
			for _, c := range cams {
				if m, ok := c.(map[string]any); ok {
					if idx, _ := m["payload_index"].(string); idx != "" {
						get(idx).Camera = m
					}
				}
			}
		}
		for k, v := range osd {
			if m, ok := v.(map[string]any); ok && payloadKey.MatchString(k) {
				get(k).Gimbal = m
			}
		}
		if cams, err := s.Cameras(drone); err == nil {
			for _, c := range cams {
				if c.SN == drone && payloadKey.MatchString(c.CameraIndex) {
					get(c.CameraIndex)
				}
			}
		}
	}
	out := make([]Payload, 0, len(found))
	for _, p := range found {
		out = append(out, *p)
	}
	// payloads reported in aircraft OSD first (they are actually mounted), then by index
	sort.Slice(out, func(i, j int) bool {
		ri, rj := out[i].Camera != nil || out[i].Gimbal != nil, out[j].Camera != nil || out[j].Gimbal != nil
		if ri != rj {
			return ri
		}
		return out[i].PayloadIndex < out[j].PayloadIndex
	})
	return out, nil
}

// CameraInput is one camera / gimbal command. See DJI Cloud API "远程控制 - 负载控制".
type CameraInput struct {
	Action       string  `json:"action"`
	PayloadIndex string  `json:"payload_index,omitempty"`
	GrabFirst    bool    `json:"grab_authority,omitempty"` // grab payload authority before the command
	ResetMode    string  `json:"reset_mode,omitempty"`     // gimbal_reset: recenter|down|yaw_recenter|pitch_down or 0-3
	CameraType   string  `json:"camera_type,omitempty"`    // wide|zoom|ir
	Locked       bool    `json:"locked,omitempty"`         // aim/look_at: lock heading
	X            float64 `json:"x,omitempty"`              // aim: 0~1
	Y            float64 `json:"y,omitempty"`              // aim: 0~1
	Direction    string  `json:"direction,omitempty"`      // nudge: up|down|left|right
	Step         float64 `json:"step,omitempty"`           // nudge: 0.05~0.5, default 0.2
	Mode         string  `json:"mode,omitempty"`           // mode: photo|video|low_light|panorama
	ZoomFactor   float64 `json:"zoom_factor,omitempty"`    // zoom: 2~200 (ir 2~20)
	Enable       bool    `json:"enable,omitempty"`         // split
	Latitude     float64 `json:"latitude,omitempty"`       // look_at
	Longitude    float64 `json:"longitude,omitempty"`      // look_at
	Height       float64 `json:"height,omitempty"`         // look_at: relative to dock (m)
	AbsHeight    float64 `json:"absolute_height,omitempty"`
}

// CameraActions documents the supported actions.
var CameraActions = map[string]string{
	"grab":            "抢夺负载控制权 payload_authority_grab",
	"gimbal_reset":    "云台复位 gimbal_reset：reset_mode=recenter 回中 / down 向下 / yaw_recenter 偏航回中 / pitch_down 俯仰向下",
	"nudge":           "云台微调：direction=up/down/left/right，step 偏移比例（基于 camera_aim）",
	"aim":             "双击画面对准 camera_aim：x,y 为画面坐标 0~1，camera_type=wide/zoom/ir",
	"look_at":         "对准某个经纬度 camera_look_at：latitude/longitude + height（相对机场）或 absolute_height（椭球高）",
	"mode":            "切换相机模式 camera_mode_switch：mode=photo/video/low_light/panorama",
	"photo":           "拍照 camera_photo_take",
	"photo_stop":      "停止拍照（全景）camera_photo_stop",
	"recording_start": "开始录像 camera_recording_start",
	"recording_stop":  "停止录像 camera_recording_stop",
	"zoom":            "变焦 camera_focal_length_set：zoom_factor 2~200（红外 2~20），camera_type=zoom/ir",
	"split":           "分屏 camera_screen_split：enable=true/false",
}

var resetModes = map[string]int{"recenter": 0, "0": 0, "down": 1, "1": 1, "yaw_recenter": 2, "2": 2, "pitch_down": 3, "3": 3}
var cameraModes = map[string]int{"photo": 0, "0": 0, "video": 1, "1": 1, "low_light": 2, "2": 2, "panorama": 3, "3": 3}

// buildCameraCommand converts a CameraInput into a DJI service method and data.
func buildCameraCommand(in CameraInput, idx string, lookAtHeight func() (float64, error)) (string, map[string]any, error) {
	d := map[string]any{"payload_index": idx}
	camType := strings.ToLower(in.CameraType)
	if camType == "" {
		camType = "wide"
	}
	switch in.Action {
	case "grab":
		return "payload_authority_grab", d, nil
	case "gimbal_reset", "recenter", "down":
		m := in.ResetMode
		if in.Action != "gimbal_reset" {
			m = in.Action
		}
		if m == "" {
			m = "recenter"
		}
		v, ok := resetModes[strings.ToLower(m)]
		if !ok {
			return "", nil, fmt.Errorf("reset_mode 只能是 recenter/down/yaw_recenter/pitch_down")
		}
		d["reset_mode"] = v
		return "gimbal_reset", d, nil
	case "aim", "nudge":
		if camType != "wide" && camType != "zoom" && camType != "ir" {
			return "", nil, fmt.Errorf("camera_type 只能是 wide/zoom/ir")
		}
		x, y := in.X, in.Y
		if in.Action == "nudge" {
			st := in.Step
			if st <= 0 {
				st = 0.2
			}
			if st > 0.5 {
				st = 0.5
			}
			x, y = 0.5, 0.5
			switch strings.ToLower(in.Direction) {
			case "up":
				y -= st
			case "down":
				y += st
			case "left":
				x -= st
			case "right":
				x += st
			default:
				return "", nil, fmt.Errorf("direction 只能是 up/down/left/right")
			}
		}
		if x < 0 || x > 1 || y < 0 || y > 1 {
			return "", nil, fmt.Errorf("x、y 必须在 0~1 之间")
		}
		d["camera_type"], d["locked"], d["x"], d["y"] = camType, in.Locked, x, y
		return "camera_aim", d, nil
	case "look_at":
		if in.Latitude < -90 || in.Latitude > 90 || in.Longitude < -180 || in.Longitude > 180 || (in.Latitude == 0 && in.Longitude == 0) {
			return "", nil, fmt.Errorf("请提供有效的 latitude/longitude")
		}
		h, err := lookAtHeight()
		if err != nil {
			return "", nil, err
		}
		if h < 2 || h > 10000 {
			return "", nil, fmt.Errorf("目标椭球高 %.1f m 超出范围 2~10000", h)
		}
		d["locked"], d["latitude"], d["longitude"], d["height"] = in.Locked, in.Latitude, in.Longitude, h
		return "camera_look_at", d, nil
	case "mode":
		v, ok := cameraModes[strings.ToLower(in.Mode)]
		if !ok {
			return "", nil, fmt.Errorf("mode 只能是 photo/video/low_light/panorama")
		}
		d["camera_mode"] = v
		return "camera_mode_switch", d, nil
	case "photo":
		return "camera_photo_take", d, nil
	case "photo_stop":
		return "camera_photo_stop", d, nil
	case "recording_start":
		return "camera_recording_start", d, nil
	case "recording_stop":
		return "camera_recording_stop", d, nil
	case "zoom":
		if camType == "wide" {
			camType = "zoom"
		}
		if camType != "zoom" && camType != "ir" {
			return "", nil, fmt.Errorf("变焦 camera_type 只能是 zoom/ir")
		}
		max := 200.0
		if camType == "ir" {
			max = 20
		}
		if in.ZoomFactor < 2 || in.ZoomFactor > max {
			return "", nil, fmt.Errorf("zoom_factor 必须在 2~%.0f 之间", max)
		}
		d["camera_type"], d["zoom_factor"] = camType, in.ZoomFactor
		return "camera_focal_length_set", d, nil
	case "split":
		d["enable"] = in.Enable
		return "camera_screen_split", d, nil
	}
	return "", nil, fmt.Errorf("不支持的 action %q", in.Action)
}

// CameraControl sends one camera/gimbal command to the aircraft of a dock.
func (s *Service) CameraControl(ctx context.Context, a Actor, dockRef string, in CameraInput) (map[string]any, error) {
	gw, _, err := s.dockOf(dockRef)
	if err != nil {
		return nil, err
	}
	idx := in.PayloadIndex
	if idx == "" {
		ps, _ := s.Payloads(gw)
		if len(ps) == 0 {
			return nil, fmt.Errorf("未找到飞行器相机负载，请指定 payload_index（如 89-0-0），或等待飞行器上线后再试")
		}
		idx = ps[0].PayloadIndex
	}
	if !payloadKey.MatchString(idx) {
		return nil, fmt.Errorf("payload_index 格式应为 {type}-{sub_type}-{gimbal_index}，如 89-0-0")
	}
	method, data, err := buildCameraCommand(in, idx, func() (float64, error) {
		if in.AbsHeight > 0 {
			return in.AbsHeight, nil
		}
		// height is relative to the dock; 0 means a target at dock level
		base, ok := s.dockEllipsoidHeight(gw)
		if !ok {
			return 0, fmt.Errorf("没有机场高度数据，请填写 absolute_height（椭球高）")
		}
		return base + in.Height, nil
	})
	if err != nil {
		return nil, err
	}
	if in.GrabFirst && method != "payload_authority_grab" {
		if _, err := s.CallService(ctx, a, gw, "payload_authority_grab", map[string]any{"payload_index": idx}); err != nil {
			return nil, fmt.Errorf("抢夺负载控制权失败: %w", err)
		}
	}
	if _, err := s.CallService(ctx, a, gw, method, data); err != nil {
		return nil, err
	}
	return map[string]any{"ok": true, "method": method, "data": data}, nil
}
