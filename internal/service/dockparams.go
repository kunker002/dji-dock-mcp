package service

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"

	"github.com/kunker002/dji-dock-mcp/internal/dji"
)

// DockParams are per-dock safety parameters used for flight tasks and one-key takeoff.
type DockParams struct {
	// SecurityTakeoffHeight: 安全起飞高度（相对机场，米，20~1500）。
	SecurityTakeoffHeight float64 `json:"security_takeoff_height"`
	// RthAltitude: 返航高度（相对机场，米，20~1500）。
	RthAltitude float64 `json:"rth_altitude"`
	// RthMode: 0 智能高度, 1 设定高度。
	RthMode int `json:"rth_mode"`
	// CommanderFlightHeight: 指点飞行高度（相对机场，米，2~3000）。
	CommanderFlightHeight float64 `json:"commander_flight_height"`
	// CommanderFlightMode: 0 智能高度飞行, 1 设定高度飞行。
	CommanderFlightMode int `json:"commander_flight_mode"`
	// CommanderModeLostAction: 指点飞行失控动作 0 继续执行, 1 执行遥控器失控动作。
	CommanderModeLostAction int `json:"commander_mode_lost_action"`
	// RcLostAction: 遥控器失控动作 0 悬停, 1 着陆, 2 返航。
	RcLostAction int `json:"rc_lost_action"`
	// OutOfControlAction: 航线失控动作 0 返航, 1 悬停, 2 降落。
	OutOfControlAction int `json:"out_of_control_action"`
	// ExitWaylineWhenRcLost: 0 继续执行航线, 1 退出航线并执行失控动作。
	ExitWaylineWhenRcLost int `json:"exit_wayline_when_rc_lost"`
	// MaxSpeed: 指点飞行最大速度 m/s (1~15)。
	MaxSpeed int `json:"max_speed"`
	// WaylinePrecisionType: -1 不下发, 0 GNSS, 1 高精度 RTK。
	WaylinePrecisionType int `json:"wayline_precision_type"`
	// MinBattery: 起飞前要求的最低电量（%），0 表示不检查。
	MinBattery int `json:"min_battery"`
	// MaxWindSpeed: 允许起飞的最大风速 m/s，0 表示不检查（使用机场上报的风速）。
	MaxWindSpeed float64 `json:"max_wind_speed"`
	// BlockOnRain: 下雨时禁止起飞。
	BlockOnRain bool `json:"block_on_rain"`
}

func DefaultDockParams() DockParams {
	return DockParams{
		SecurityTakeoffHeight: 100, RthAltitude: 100, RthMode: 1, CommanderFlightHeight: 100, CommanderFlightMode: 1,
		CommanderModeLostAction: 1, RcLostAction: 2, OutOfControlAction: 0, ExitWaylineWhenRcLost: 1, MaxSpeed: 12,
		WaylinePrecisionType: -1, MinBattery: 30, MaxWindSpeed: 12, BlockOnRain: true,
	}
}

func (p DockParams) Validate() error {
	switch {
	case p.SecurityTakeoffHeight < 20 || p.SecurityTakeoffHeight > 1500:
		return errors.New("安全起飞高度需在 20~1500 米")
	case p.RthAltitude < 20 || p.RthAltitude > 1500:
		return errors.New("返航高度需在 20~1500 米")
	case p.CommanderFlightHeight < 2 || p.CommanderFlightHeight > 3000:
		return errors.New("指点飞行高度需在 2~3000 米")
	case p.MaxSpeed < 1 || p.MaxSpeed > 15:
		return errors.New("最大速度需在 1~15 m/s")
	case p.RthMode < 0 || p.RthMode > 1, p.CommanderFlightMode < 0 || p.CommanderFlightMode > 1,
		p.CommanderModeLostAction < 0 || p.CommanderModeLostAction > 1, p.RcLostAction < 0 || p.RcLostAction > 2,
		p.OutOfControlAction < 0 || p.OutOfControlAction > 2, p.ExitWaylineWhenRcLost < 0 || p.ExitWaylineWhenRcLost > 1,
		p.WaylinePrecisionType < -1 || p.WaylinePrecisionType > 1:
		return errors.New("参数枚举值不合法")
	case p.MinBattery < 0 || p.MinBattery > 100:
		return errors.New("最低电量需在 0~100")
	}
	return nil
}

func dockParamsKey(sn string) string { return "dock_params:" + sn }

// GetDockParams returns the saved parameters of a dock (defaults if none saved).
func (s *Service) GetDockParams(ref string) (DockParams, error) {
	d, err := s.St.FindDevice(ref)
	if err != nil {
		return DockParams{}, ErrDeviceNotFound
	}
	p := DefaultDockParams()
	_, err = s.St.GetSetting(dockParamsKey(d.SN), &p)
	return p, err
}

func (s *Service) SaveDockParams(ref string, p DockParams) error {
	d, err := s.St.FindDevice(ref)
	if err != nil {
		return ErrDeviceNotFound
	}
	if d.Domain != dji.DomainDock {
		return errors.New("安全起飞参数仅适用于机场")
	}
	if err := p.Validate(); err != nil {
		return err
	}
	return s.St.PutSetting(dockParamsKey(d.SN), p)
}

// preflight checks dock telemetry against the dock's safety parameters.
func (s *Service) preflight(dockSN string, p DockParams) error {
	s.mu.RLock()
	r := s.rt[dockSN]
	var osd map[string]any
	if r != nil {
		osd = r.osd
	}
	s.mu.RUnlock()
	if osd == nil {
		return nil
	}
	if p.MaxWindSpeed > 0 {
		if w, ok := num(osd, "wind_speed"); ok && w > p.MaxWindSpeed {
			return fmt.Errorf("安全检查未通过：当前风速 %.1fm/s 超过上限 %.1fm/s", w, p.MaxWindSpeed)
		}
	}
	if p.BlockOnRain {
		if rain, ok := num(osd, "rainfall"); ok && rain > 0 {
			return errors.New("安全检查未通过：机场检测到降雨")
		}
	}
	if p.MinBattery > 0 {
		if cs, ok := osd["drone_charge_state"].(map[string]any); ok {
			if pct, ok := num(cs, "capacity_percent"); ok && int(pct) < p.MinBattery {
				return fmt.Errorf("安全检查未通过：飞行器电量 %d%% 低于 %d%%", int(pct), p.MinBattery)
			}
		}
	}
	return nil
}

// dockEllipsoidHeight returns the dock's reported ellipsoid height (osd.height).
func (s *Service) dockEllipsoidHeight(dockSN string) (float64, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if r := s.rt[dockSN]; r != nil {
		return num(r.osd, "height")
	}
	return 0, false
}

func (s *Service) dockOf(ref string) (string, *DockParams, error) {
	gw, d, err := s.gatewayOf(ref)
	if err != nil {
		return "", nil, err
	}
	gd, err := s.St.GetDevice(gw)
	if err != nil || gd.Domain != dji.DomainDock {
		return "", nil, fmt.Errorf("%s 不是机场或未挂载在机场下", d.SN)
	}
	p, err := s.GetDockParams(gw)
	if err != nil {
		return "", nil, err
	}
	return gw, &p, nil
}

// TakeoffInput describes a one-key takeoff to a target point.
type TakeoffInput struct {
	DockSN    string  `json:"dock_sn"`
	Latitude  float64 `json:"latitude"`  // WGS84
	Longitude float64 `json:"longitude"` // WGS84
	// Height is the target height relative to the dock (m). Defaults to the dock's commander_flight_height.
	Height float64 `json:"height,omitempty"`
	// AbsoluteHeight, when > 0, is used as ellipsoid target height directly.
	AbsoluteHeight float64 `json:"absolute_height,omitempty"`
	MaxSpeed       int     `json:"max_speed,omitempty"`
}

// TakeoffToPoint grabs flight authority and sends takeoff_to_point with the dock's safety parameters.
func (s *Service) TakeoffToPoint(ctx context.Context, a Actor, in TakeoffInput) (map[string]any, error) {
	gw, p, err := s.dockOf(in.DockSN)
	if err != nil {
		return nil, err
	}
	if in.Latitude < -90 || in.Latitude > 90 || in.Longitude < -180 || in.Longitude > 180 || (in.Latitude == 0 && in.Longitude == 0) {
		return nil, errors.New("目标经纬度不合法")
	}
	if err := s.preflight(gw, *p); err != nil {
		return nil, err
	}
	target, rel, err := s.targetHeight(gw, *p, in.Height, in.AbsoluteHeight)
	if err != nil {
		return nil, err
	}
	speed := p.MaxSpeed
	if in.MaxSpeed > 0 {
		speed = min(in.MaxSpeed, 15)
	}
	if _, err := s.CallService(ctx, a, gw, "flight_authority_grab", map[string]any{}); err != nil {
		return nil, fmt.Errorf("抢夺飞行控制权失败: %w", err)
	}
	flightID := uuid.NewString()
	data := map[string]any{
		"flight_id":                  flightID,
		"target_latitude":            in.Latitude,
		"target_longitude":           in.Longitude,
		"target_height":              target,
		"security_takeoff_height":    p.SecurityTakeoffHeight,
		"rth_altitude":               p.RthAltitude,
		"rth_mode":                   p.RthMode,
		"rc_lost_action":             p.RcLostAction,
		"exit_wayline_when_rc_lost":  p.ExitWaylineWhenRcLost,
		"commander_mode_lost_action": p.CommanderModeLostAction,
		"commander_flight_mode":      p.CommanderFlightMode,
		"commander_flight_height":    p.CommanderFlightHeight,
		"max_speed":                  speed,
	}
	if _, err := s.CallService(ctx, a, gw, "takeoff_to_point", data); err != nil {
		return nil, err
	}
	return map[string]any{"ok": true, "dock_sn": gw, "flight_id": flightID, "target_height": target, "relative_height": rel,
		"params": data, "hint": "起飞进度见 get_recent_events(method=takeoff_to_point_progress)"}, nil
}

func (s *Service) targetHeight(gw string, p DockParams, rel, abs float64) (float64, float64, error) {
	if abs > 0 {
		return abs, 0, nil
	}
	if rel <= 0 {
		rel = p.CommanderFlightHeight
	}
	base, ok := s.dockEllipsoidHeight(gw)
	if !ok {
		return 0, 0, errors.New("未获取到机场高度（osd.height），请稍后重试或传 absolute_height（椭球高）")
	}
	t := base + rel
	if t < 2 || t > 10000 {
		return 0, 0, errors.New("目标高度超出范围 2~10000 米")
	}
	return t, rel, nil
}

// FlyToPoint sends fly_to_point to an airborne aircraft.
func (s *Service) FlyToPoint(ctx context.Context, a Actor, dockRef string, lat, lng, height, absHeight float64, speed int) (map[string]any, error) {
	gw, p, err := s.dockOf(dockRef)
	if err != nil {
		return nil, err
	}
	target, _, err := s.targetHeight(gw, *p, height, absHeight)
	if err != nil {
		return nil, err
	}
	if speed <= 0 {
		speed = p.MaxSpeed
	}
	id := uuid.NewString()
	data := map[string]any{"fly_to_id": id, "max_speed": min(speed, 15),
		"points": []map[string]any{{"latitude": lat, "longitude": lng, "height": target}}}
	if _, err := s.CallService(ctx, a, gw, "fly_to_point", data); err != nil {
		return nil, err
	}
	return map[string]any{"ok": true, "fly_to_id": id, "target_height": target}, nil
}

func (s *Service) FlyToPointStop(ctx context.Context, a Actor, dockRef string) error {
	gw, _, err := s.dockOf(dockRef)
	if err != nil {
		return err
	}
	_, err = s.CallService(ctx, a, gw, "fly_to_point_stop", map[string]any{})
	return err
}
