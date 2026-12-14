package service

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/kunker002/dji-dock-mcp/internal/dji"
	"github.com/kunker002/dji-dock-mcp/internal/settings"
	"github.com/kunker002/dji-dock-mcp/internal/store"
)

// HandleMessage implements dji.Handler.
func (s *Service) HandleMessage(brokerID, kind, sn, suffix string, msg *dji.Message, raw []byte) {
	s.mu.Lock()
	prev, known := s.devBroker[sn]
	s.devBroker[sn] = brokerID
	s.mu.Unlock()
	if !known || prev != brokerID {
		_ = s.St.SetDeviceBroker(sn, brokerID)
	}
	switch {
	case kind == "sys" && suffix == dji.TopicStatus:
		s.onStatus(sn, msg)
	case kind == "thing" && suffix == dji.TopicOSD:
		s.onTelemetry(sn, msg, true)
	case kind == "thing" && suffix == dji.TopicState:
		s.onTelemetry(sn, msg, false)
	case kind == "thing" && suffix == dji.TopicEvents:
		s.onEvent(sn, msg)
	case kind == "thing" && suffix == dji.TopicRequests:
		s.onRequest(sn, msg)
	}
}

func (s *Service) onStatus(gw string, msg *dji.Message) {
	if msg.Method != "update_topo" {
		return
	}
	var t dji.UpdateTopo
	if err := json.Unmarshal(msg.Data, &t); err != nil {
		s.Log.Warn("bad update_topo", "sn", gw, "err", err)
		return
	}
	// An update_topo with no domain info usually means the gateway is going offline.
	if t.Domain == 0 && t.Type == 0 && len(t.SubDevices) == 0 {
		if d, err := s.St.GetDevice(gw); err == nil && d.Domain != 0 {
			_ = s.St.SetSubDevicesOffline(gw, nil)
			_ = s.St.SetDeviceOnline(gw, false)
			_ = s.Hub.Publish(s.brokerOf(gw), dji.SysTopic(gw, "status_reply"), msg.Reply(map[string]any{"result": 0}))
			return
		}
	}
	broker := s.brokerOf(gw)
	dom, typ, sub := int(t.Domain), int(t.Type), int(t.SubType)
	_ = s.St.UpsertDeviceTopo(&store.Device{
		SN: gw, GatewaySN: gw, Domain: dom, Type: typ, SubType: sub,
		Model: dji.ModelKey(dom, typ, sub), ThingVersion: t.ThingVersion, Online: true, BrokerID: broker,
	})
	keep := []string{}
	for _, sd := range t.SubDevices {
		keep = append(keep, sd.SN)
		sdom, styp, ssub := int(sd.Domain), int(sd.Type), int(sd.SubType)
		_ = s.St.UpsertDeviceTopo(&store.Device{
			SN: sd.SN, GatewaySN: gw, Domain: sdom, Type: styp, SubType: ssub,
			Model: dji.ModelKey(sdom, styp, ssub), ThingVersion: sd.ThingVersion, Online: true, BrokerID: broker,
		})
	}
	_ = s.St.SetSubDevicesOffline(gw, keep)
	s.Log.Info("update_topo", "gateway", gw, "model", dji.ModelName(dom, typ, sub), "sub_devices", keep)
	_ = s.Hub.Publish(broker, dji.SysTopic(gw, "status_reply"), msg.Reply(map[string]any{"result": 0}))
}

func (s *Service) onTelemetry(sn string, msg *dji.Message, isOSD bool) {
	var data map[string]any
	if err := json.Unmarshal(msg.Data, &data); err != nil {
		return
	}
	// For RC gateways the OSD topic of a sub-device is published by the gateway with gateway field differing;
	// the topic SN always identifies the device the data belongs to.
	now := time.Now().UnixMilli()
	s.mu.Lock()
	r := s.rt[sn]
	if r == nil {
		r = &runtime{osd: map[string]any{}, state: map[string]any{}}
		s.rt[sn] = r
	}
	target := r.state
	if isOSD {
		target = r.osd
		r.osdAt = now
	} else {
		r.stateAt = now
	}
	for k, v := range data {
		target[k] = v
	}
	s.lastSeen[sn] = now
	s.mu.Unlock()

	if !isOSD {
		if v, ok := data["firmware_version"].(string); ok && v != "" {
			_ = s.St.SetFirmwareVersion(sn, v)
		}
		if lc, ok := data["live_capacity"]; ok {
			b, _ := json.Marshal(lc)
			var cap dji.LiveCapacity
			if json.Unmarshal(b, &cap) == nil {
				s.mu.Lock()
				s.liveCaps[sn] = &cap
				s.mu.Unlock()
				// Devices only report live_capacity on change, so persist it across restarts.
				_ = s.St.PutSetting("live_capacity:"+sn, &cap)
			}
		}
		if ls, ok := data["live_status"]; ok {
			s.pushEvent(Event{Time: now, GatewaySN: sn, Topic: "state", Method: "live_status", Data: mustJSON(ls)})
		}
	}
	// Devices that report telemetry are online even if we missed update_topo (e.g. after a restart).
	if d, err := s.St.GetDevice(sn); err == nil && !d.Online {
		_ = s.St.SetDeviceOnline(sn, true)
	}
}

func mustJSON(v any) json.RawMessage {
	b, _ := json.Marshal(v)
	return b
}

func (s *Service) onEvent(gw string, msg *dji.Message) {
	s.pushEvent(Event{Time: time.Now().UnixMilli(), GatewaySN: gw, Topic: "events", Method: msg.Method, Data: msg.Data})
	switch msg.Method {
	case "flighttask_progress":
		s.onFlightProgress(msg.Data)
	case "file_upload_callback":
		s.onFileUpload(gw, msg.Data)
	case "hms":
		s.onHMS(gw, msg.Data)
	case "flighttask_ready":
		var d struct {
			FlightIDs []string `json:"flight_ids"`
		}
		if json.Unmarshal(msg.Data, &d) == nil {
			for _, id := range d.FlightIDs {
				go s.executeFlightTask(context.Background(), Actor{Source: "system", Name: "flighttask_ready"}, id)
			}
		}
	}
	if msg.NeedReply == 1 {
		_ = s.Hub.Publish(s.brokerOf(gw), dji.ThingTopic(gw, "events_reply"), msg.Reply(map[string]any{"result": 0}))
	}
}

func (s *Service) onFlightProgress(data json.RawMessage) {
	var d struct {
		Result int `json:"result"`
		Output struct {
			Ext struct {
				FlightID             string `json:"flight_id"`
				CurrentWaypointIndex int    `json:"current_waypoint_index"`
				TrackID              string `json:"track_id"`
			} `json:"ext"`
			Progress struct {
				CurrentStep int `json:"current_step"`
				Percent     int `json:"percent"`
			} `json:"progress"`
			Status string `json:"status"`
		} `json:"output"`
	}
	if json.Unmarshal(data, &d) != nil || d.Output.Ext.FlightID == "" {
		return
	}
	msg := ""
	if d.Result != 0 {
		msg = dji.ErrorText(d.Result)
	}
	_ = s.St.UpdateFlightTaskStatus(d.Output.Ext.FlightID, d.Output.Status, msg, d.Output.Progress.Percent, d.Output.Progress.CurrentStep)
}

func (s *Service) onFileUpload(gw string, data json.RawMessage) {
	var d struct {
		File struct {
			ObjectKey string `json:"object_key"`
			Name      string `json:"name"`
			Path      string `json:"path"`
			Ext       struct {
				FlightID        string `json:"flight_id"`
				DroneModelKey   string `json:"drone_model_key"`
				PayloadModelKey string `json:"payload_model_key"`
				IsOriginal      *bool  `json:"is_original"`
			} `json:"ext"`
			Metadata json.RawMessage `json:"metadata"`
		} `json:"file"`
	}
	if json.Unmarshal(data, &d) != nil || d.File.ObjectKey == "" {
		return
	}
	orig := true
	if d.File.Ext.IsOriginal != nil {
		orig = *d.File.Ext.IsOriginal
	}
	_ = s.St.InsertMedia(&store.MediaFile{
		ObjectKey: d.File.ObjectKey, Name: d.File.Name, Path: d.File.Path, GatewaySN: gw,
		FlightID: d.File.Ext.FlightID, DroneModelKey: d.File.Ext.DroneModelKey, PayloadModelKey: d.File.Ext.PayloadModelKey,
		IsOriginal: orig, Metadata: d.File.Metadata,
	})
}

func (s *Service) onHMS(gw string, data json.RawMessage) {
	var d struct {
		List []struct {
			Level      int             `json:"level"`
			Module     int             `json:"module"`
			InTheSky   int             `json:"in_the_sky"`
			Code       string          `json:"code"`
			DeviceType string          `json:"device_type"`
			Args       json.RawMessage `json:"args"`
		} `json:"list"`
	}
	if json.Unmarshal(data, &d) != nil {
		return
	}
	for _, h := range d.List {
		_ = s.St.InsertHMS(&store.HMSAlert{GatewaySN: gw, DeviceType: h.DeviceType, Level: h.Level, Module: h.Module,
			Code: h.Code, InTheSky: h.InTheSky == 1, Args: h.Args})
	}
}

// onRequest answers device-initiated requests (thing/product/{sn}/requests).
func (s *Service) onRequest(gw string, msg *dji.Message) {
	cfg := s.Settings.Get()
	reply := func(result int, output any) {
		data := map[string]any{"result": result}
		if output != nil {
			data["output"] = output
		}
		if err := s.Hub.Publish(s.brokerOf(gw), dji.ThingTopic(gw, "requests_reply"), msg.Reply(data)); err != nil {
			s.Log.Warn("requests_reply failed", "method", msg.Method, "err", err)
		}
	}
	s.pushEvent(Event{Time: time.Now().UnixMilli(), GatewaySN: gw, Topic: "requests", Method: msg.Method, Data: msg.Data})

	switch msg.Method {
	case "config":
		reply(0, map[string]any{
			"ntp_server_host": cfg.Platform.NTPServerHost,
			"app_id":          cfg.Platform.AppID,
			"app_key":         cfg.Platform.AppKey,
			"app_license":     cfg.Platform.AppLicense,
		})

	case "airport_bind_status":
		var d struct {
			Devices []struct {
				SN string `json:"sn"`
			} `json:"devices"`
		}
		_ = json.Unmarshal(msg.Data, &d)
		list := []map[string]any{}
		for _, dv := range d.Devices {
			bound, callsign := false, ""
			if rec, err := s.St.GetDevice(dv.SN); err == nil {
				bound, callsign = rec.Bound, rec.Callsign
			}
			list = append(list, map[string]any{
				"sn":                          dv.SN,
				"is_device_bind_organization": bound,
				"organization_id":             cfg.Platform.WorkspaceID,
				"organization_name":           cfg.Platform.OrganizationName,
				"device_callsign":             callsign,
			})
		}
		reply(0, map[string]any{"bind_status": list})

	case "airport_organization_get":
		var d struct {
			DeviceBindingCode string `json:"device_binding_code"`
			OrganizationID    string `json:"organization_id"`
		}
		_ = json.Unmarshal(msg.Data, &d)
		if ok, reason := orgAccepted(cfg.Platform, d.OrganizationID, d.DeviceBindingCode); !ok {
			s.rejectBind(gw, "airport_organization_get", reason)
			reply(210231, map[string]any{})
			return
		}
		reply(0, map[string]any{"organization_name": cfg.Platform.OrganizationName})

	case "airport_organization_bind":
		var d struct {
			BindDevices []struct {
				DeviceBindingCode string `json:"device_binding_code"`
				OrganizationID    string `json:"organization_id"`
				DeviceCallsign    string `json:"device_callsign"`
				SN                string `json:"sn"`
				DeviceModelKey    string `json:"device_model_key"`
			} `json:"bind_devices"`
		}
		_ = json.Unmarshal(msg.Data, &d)
		errs := []map[string]any{}
		for _, b := range d.BindDevices {
			ok, reason := orgAccepted(cfg.Platform, b.OrganizationID, b.DeviceBindingCode)
			if ok && !cfg.Platform.AutoBind {
				ok, reason = false, "后台关闭了「自动接受设备绑定」"
			}
			if !ok {
				s.rejectBind(b.SN, "airport_organization_bind", reason)
				errs = append(errs, map[string]any{"sn": b.SN, "err_code": 210231})
				continue
			}
			if err := s.St.BindDevice(b.SN, cfg.Platform.WorkspaceID, b.DeviceCallsign); err != nil {
				errs = append(errs, map[string]any{"sn": b.SN, "err_code": 210232})
			}
		}
		reply(0, map[string]any{"err_infos": errs})

	case "storage_config_get":
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		sc, err := s.OSS.StorageConfig(ctx, cfg.OSS)
		if err != nil {
			s.Log.Error("storage_config_get", "err", err)
			reply(1, nil)
			return
		}
		reply(0, sc)

	case "flighttask_resource_get":
		var d struct {
			FlightID string `json:"flight_id"`
		}
		_ = json.Unmarshal(msg.Data, &d)
		file, err := s.flightTaskFile(d.FlightID)
		if err != nil {
			reply(1, nil)
			return
		}
		reply(0, map[string]any{"file": file})

	case "flight_areas_get":
		reply(0, map[string]any{"files": []any{}})

	default:
		if strings.TrimSpace(msg.Method) != "" {
			s.Log.Debug("unhandled request", "method", msg.Method, "sn", gw)
		}
	}
}

// orgAccepted decides whether a dock may join the organization.
//
// The binding code (if configured) is the real secret. The organization ID entered in Pilot 2 must match the
// configured workspace ID only when StrictOrganization is on, or when no binding code is configured and
// auto-bind is off. Comparison ignores case and surrounding spaces.
func orgAccepted(p settings.Platform, orgID, code string) (bool, string) {
	eq := func(a, b string) bool { return strings.EqualFold(strings.TrimSpace(a), strings.TrimSpace(b)) }
	if p.DeviceBindingCode != "" && !eq(code, p.DeviceBindingCode) {
		return false, fmt.Sprintf("绑定码不匹配（设备填写 %q）", code)
	}
	needOrg := p.StrictOrganization || (p.DeviceBindingCode == "" && !p.AutoBind)
	if needOrg && !eq(orgID, p.WorkspaceID) {
		return false, fmt.Sprintf("组织 ID 不匹配（设备填写 %q，平台配置 %q）", orgID, p.WorkspaceID)
	}
	return true, ""
}

func (s *Service) rejectBind(sn, method, reason string) {
	s.Log.Warn("dock bind rejected", "sn", sn, "method", method, "reason", reason)
	s.pushEvent(Event{Time: time.Now().UnixMilli(), GatewaySN: sn, Topic: "platform", Method: method + "_rejected",
		Data: mustJSON(map[string]any{"reason": reason})})
}
