// Package service contains the platform business logic shared by the admin API and the MCP server.
package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/kunker002/dji-dock-mcp/internal/dji"
	"github.com/kunker002/dji-dock-mcp/internal/oss"
	"github.com/kunker002/dji-dock-mcp/internal/settings"
	"github.com/kunker002/dji-dock-mcp/internal/store"
)

// Actor identifies who triggered an operation (for audit logs).
type Actor struct {
	Source string // admin | mcp | system
	Name   string
}

var (
	ErrControlDisabled = errors.New("控制类操作已在后台关闭 (MCP allow_control=false)")
	ErrDeviceNotFound  = errors.New("设备不存在")
)

type runtime struct {
	osd     map[string]any
	osdAt   int64
	state   map[string]any
	stateAt int64
}

// Event is a device event kept in memory for quick inspection.
type Event struct {
	Time      int64           `json:"time"`
	GatewaySN string          `json:"gateway_sn"`
	Topic     string          `json:"topic"`
	Method    string          `json:"method"`
	Data      json.RawMessage `json:"data"`
}

type Service struct {
	St       *store.Store
	Settings *settings.Manager
	Hub      *dji.Hub
	OSS      *oss.Issuer
	DataDir  string
	Log      *slog.Logger

	mu        sync.RWMutex
	rt        map[string]*runtime
	lastSeen  map[string]int64
	devBroker map[string]string
	liveCaps  map[string]*dji.LiveCapacity
	lives     map[string]*LiveStream
	events    []Event

	timersMu sync.Mutex
	timers   map[string]*time.Timer
}

func New(st *store.Store, sm *settings.Manager, issuer *oss.Issuer, dataDir string, log *slog.Logger) *Service {
	s := &Service{
		St: st, Settings: sm, OSS: issuer, DataDir: dataDir, Log: log,
		rt:        map[string]*runtime{},
		lastSeen:  map[string]int64{},
		devBroker: map[string]string{},
		liveCaps:  map[string]*dji.LiveCapacity{},
		lives:     map[string]*LiveStream{},
		timers:    map[string]*time.Timer{},
	}
	s.Hub = dji.NewHub(s, log.With("component", "mqtt"))
	return s
}

func (s *Service) WaylineDir() string { return filepath.Join(s.DataDir, "waylines") }

// Start connects MQTT and starts background workers.
func (s *Service) Start(ctx context.Context) {
	_ = os.MkdirAll(s.WaylineDir(), 0o755)
	s.syncBrokers(s.Settings.Get().MQTT)
	s.Settings.OnChange(func(old, nw settings.All) {
		s.syncBrokers(nw.MQTT)
		if old.OSS != nw.OSS {
			s.OSS.Invalidate()
		}
	})
	s.restoreTimers()
	go s.watchdog(ctx)
}

func (s *Service) syncBrokers(c settings.MQTT) {
	cfgs := []dji.Config{}
	for _, b := range c.Brokers {
		if !b.Enabled || b.BrokerURL == "" {
			continue
		}
		cfgs = append(cfgs, dji.Config{ID: b.ID, Name: b.Name, BrokerURL: b.BrokerURL, Username: b.Username, Password: b.Password, ClientID: b.ClientID})
	}
	s.Hub.Sync(cfgs)
}

// brokerOf returns the broker a gateway was last seen on ("" = unknown, use the first connected broker).
func (s *Service) brokerOf(gatewaySN string) string {
	s.mu.RLock()
	b, ok := s.devBroker[gatewaySN]
	s.mu.RUnlock()
	if ok {
		return b
	}
	if d, err := s.St.GetDevice(gatewaySN); err == nil {
		return d.BrokerID
	}
	return ""
}

func (s *Service) serviceTimeout() time.Duration {
	t := s.Settings.Get().MQTT.ServiceTimeoutSec
	if t <= 0 {
		t = 30
	}
	return time.Duration(t) * time.Second
}

// watchdog marks devices offline when they stop reporting and flushes last-seen timestamps.
func (s *Service) watchdog(ctx context.Context) {
	tk := time.NewTicker(15 * time.Second)
	defer tk.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tk.C:
		}
		s.mu.Lock()
		seen := s.lastSeen
		s.lastSeen = map[string]int64{}
		s.mu.Unlock()
		for sn := range seen {
			_ = s.St.TouchDevice(sn)
		}
		devs, err := s.St.ListDevices()
		if err != nil {
			continue
		}
		cutoff := time.Now().Add(-90 * time.Second).UnixMilli()
		for _, d := range devs {
			if !d.Online {
				continue
			}
			s.mu.RLock()
			last := int64(0)
			if r := s.rt[d.SN]; r != nil {
				last = max(r.osdAt, r.stateAt)
			}
			s.mu.RUnlock()
			if last == 0 {
				last = d.LastSeenAt
			}
			if last < cutoff {
				s.Log.Info("device offline (timeout)", "sn", d.SN)
				_ = s.St.SetDeviceOnline(d.SN, false)
			}
		}
	}
}

func (s *Service) pushEvent(e Event) {
	s.mu.Lock()
	s.events = append(s.events, e)
	if len(s.events) > 500 {
		s.events = append([]Event(nil), s.events[len(s.events)-400:]...)
	}
	s.mu.Unlock()
}

// RecentEvents returns recent device events, newest first.
func (s *Service) RecentEvents(gatewaySN, method string, limit int) []Event {
	if limit <= 0 {
		limit = 50
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := []Event{}
	for i := len(s.events) - 1; i >= 0 && len(out) < limit; i-- {
		e := s.events[i]
		if gatewaySN != "" && e.GatewaySN != gatewaySN {
			continue
		}
		if method != "" && e.Method != method {
			continue
		}
		out = append(out, e)
	}
	return out
}

func (s *Service) audit(a Actor, gw, method string, req any, res string) {
	b, _ := json.Marshal(req)
	s.St.InsertAudit(&store.AuditLog{Source: a.Source, Actor: a.Name, GatewaySN: gw, Method: method, Request: string(b), Result: res})
}

// CallService calls a device service, records an audit entry and converts non-zero results to errors.
func (s *Service) CallService(ctx context.Context, a Actor, gatewaySN, method string, data any) (*dji.ServiceReply, error) {
	if data == nil {
		data = map[string]any{}
	}
	rep, err := s.Hub.CallService(ctx, s.brokerOf(gatewaySN), gatewaySN, method, data, s.serviceTimeout())
	switch {
	case err != nil:
		s.audit(a, gatewaySN, method, data, "error: "+err.Error())
		return nil, err
	case rep.Result != 0:
		s.audit(a, gatewaySN, method, data, fmt.Sprintf("result=%d", rep.Result))
		return rep, fmt.Errorf("设备返回失败: %s (%d)", dji.ErrorText(rep.Result), rep.Result)
	}
	s.audit(a, gatewaySN, method, data, "ok")
	return rep, nil
}

// ---------------- devices ----------------

// DeviceView is a device with its realtime telemetry summary.
type DeviceView struct {
	*store.Device
	ModelName string         `json:"model_name"`
	Kind      string         `json:"kind"` // dock | drone | rc | other
	Summary   map[string]any `json:"summary,omitempty"`
	OSDAt     int64          `json:"osd_at,omitempty"`
	OSD       map[string]any `json:"osd,omitempty"`
	State     map[string]any `json:"state,omitempty"`
}

func kindOf(domain int) string {
	switch domain {
	case dji.DomainDock:
		return "dock"
	case dji.DomainDrone:
		return "drone"
	case dji.DomainRC:
		return "rc"
	}
	return "other"
}

func (s *Service) view(d *store.Device, withRaw bool) *DeviceView {
	v := &DeviceView{Device: d, ModelName: dji.ModelName(d.Domain, d.Type, d.SubType), Kind: kindOf(d.Domain)}
	s.mu.RLock()
	r := s.rt[d.SN]
	if r != nil {
		v.OSDAt = r.osdAt
		v.Summary = summarize(v.Kind, r.osd)
		if withRaw {
			v.OSD = cloneMap(r.osd)
			v.State = cloneMap(r.state)
		}
	}
	s.mu.RUnlock()
	return v
}

func cloneMap(m map[string]any) map[string]any {
	if m == nil {
		return nil
	}
	b, _ := json.Marshal(m)
	var out map[string]any
	_ = json.Unmarshal(b, &out)
	return out
}

func (s *Service) ListDevices(onlineOnly bool) ([]*DeviceView, error) {
	devs, err := s.St.ListDevices()
	if err != nil {
		return nil, err
	}
	out := []*DeviceView{}
	for _, d := range devs {
		if onlineOnly && !d.Online {
			continue
		}
		out = append(out, s.view(d, false))
	}
	return out, nil
}

func (s *Service) GetDevice(sn string, withRaw bool) (*DeviceView, error) {
	d, err := s.St.FindDevice(sn)
	if errors.Is(err, store.ErrNotFound) {
		return nil, ErrDeviceNotFound
	}
	if err != nil {
		return nil, err
	}
	return s.view(d, withRaw), nil
}

// gatewayOf resolves sn (SN, alias or callsign) and returns the gateway SN that relays commands for it.
func (s *Service) gatewayOf(sn string) (string, *store.Device, error) {
	d, err := s.St.FindDevice(sn)
	if err != nil {
		return "", nil, ErrDeviceNotFound
	}
	if d.GatewaySN == "" || d.Domain == dji.DomainDock || d.Domain == dji.DomainRC {
		return d.SN, d, nil
	}
	return d.GatewaySN, d, nil
}

var dockModes = map[int]string{0: "空闲中", 1: "现场调试", 2: "远程调试", 3: "固件升级中", 4: "作业中", 5: "待标定"}
var droneModes = map[int]string{0: "待机", 1: "起飞准备", 2: "起飞准备完毕", 3: "手动飞行", 4: "自动起飞", 5: "航线飞行",
	6: "全景拍照", 7: "智能跟随", 8: "ADS-B 躲避", 9: "自动返航", 10: "自动降落", 11: "强制降落", 12: "三桨叶降落",
	13: "升级中", 14: "未连接", 15: "APAS", 16: "虚拟摇杆状态", 17: "指令飞行", 18: "空中 RTK 收敛模式", 19: "机场选址中", 20: "POI 环绕"}
var coverStates = map[int]string{0: "关闭", 1: "打开", 2: "半开", 3: "舱盖状态异常"}

func num(m map[string]any, k string) (float64, bool) {
	v, ok := m[k]
	if !ok {
		return 0, false
	}
	f, ok := v.(float64)
	return f, ok
}

func summarize(kind string, osd map[string]any) map[string]any {
	if osd == nil {
		return nil
	}
	out := map[string]any{}
	copyKeys := func(keys ...string) {
		for _, k := range keys {
			if v, ok := osd[k]; ok {
				out[k] = v
			}
		}
	}
	switch kind {
	case "dock":
		copyKeys("latitude", "longitude", "height", "drone_in_dock", "environment_temperature", "temperature", "humidity",
			"rainfall", "wind_speed", "network_state", "drone_charge_state", "sub_device", "job_number", "activation_time",
			"emergency_stop_state", "alarm_state", "putter_state", "storage")
		if m, ok := num(osd, "mode_code"); ok {
			out["mode_code"] = int(m)
			out["mode"] = dockModes[int(m)]
		}
		if c, ok := num(osd, "cover_state"); ok {
			out["cover_state"] = int(c)
			out["cover"] = coverStates[int(c)]
		}
	case "drone":
		copyKeys("latitude", "longitude", "height", "elevation", "attitude_head", "horizontal_speed", "vertical_speed",
			"wind_speed", "home_distance", "total_flight_time", "total_flight_distance", "gear", "position_state")
		if m, ok := num(osd, "mode_code"); ok {
			out["mode_code"] = int(m)
			out["mode"] = droneModes[int(m)]
		}
		if b, ok := osd["battery"].(map[string]any); ok {
			out["battery_percent"] = b["capacity_percent"]
			out["remain_flight_time"] = b["remain_flight_time"]
		}
	default:
		copyKeys("latitude", "longitude", "height", "capacity_percent")
	}
	return out
}

// SetDeviceMeta updates admin-managed fields of a device.
func (s *Service) SetDeviceMeta(sn, nickname string, bound *bool) error {
	return s.St.UpdateDeviceMeta(sn, nickname, bound)
}
