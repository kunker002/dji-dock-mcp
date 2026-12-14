// Command dock-simulator pretends to be a DJI Dock 2 + Matrice 3D on MQTT, for local testing without hardware.
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"math"
	"strings"
	"sync"
	"time"

	mqtt "github.com/eclipse/paho.mqtt.golang"
	"github.com/google/uuid"
)

type msg struct {
	TID       string          `json:"tid"`
	BID       string          `json:"bid"`
	Timestamp int64           `json:"timestamp"`
	Gateway   string          `json:"gateway,omitempty"`
	Method    string          `json:"method,omitempty"`
	NeedReply int             `json:"need_reply,omitempty"`
	Data      json.RawMessage `json:"data"`
}

var (
	broker   = flag.String("broker", "tcp://127.0.0.1:1883", "MQTT broker")
	user     = flag.String("user", "dock", "MQTT username")
	pass     = flag.String("pass", "dock123456", "MQTT password")
	dockSN   = flag.String("dock", "SIMDOCK0001", "dock SN")
	droneSN  = flag.String("drone", "SIMDRONE001", "drone SN")
	orgID    = flag.String("org", "e3dea0f5-37f2-4d79-ae58-490af3228069", "organization (workspace) ID to bind")
	bindCode = flag.String("code", "", "device binding code")
)

type sim struct {
	c       mqtt.Client
	mu      sync.Mutex
	debug   bool
	cover   int
	mode    int
	inDock  int
	flying  bool
	flight  string
	pending map[string]chan msg
	// camera / gimbal state of payload 89-0-0
	camMode, recording int
	zoom, pitch, yaw   float64
}

func (s *sim) pub(topic, method string, data any, needReply bool) string {
	b, _ := json.Marshal(data)
	m := msg{TID: uuid.NewString(), BID: uuid.NewString(), Timestamp: time.Now().UnixMilli(), Gateway: *dockSN, Method: method, Data: b}
	if needReply {
		m.NeedReply = 1
	}
	out, _ := json.Marshal(m)
	s.c.Publish(topic, 1, false, out).Wait()
	return m.TID
}

func (s *sim) request(method string, data any) msg {
	ch := make(chan msg, 1)
	b, _ := json.Marshal(data)
	m := msg{TID: uuid.NewString(), BID: uuid.NewString(), Timestamp: time.Now().UnixMilli(), Gateway: *dockSN, Method: method, Data: b}
	s.mu.Lock()
	s.pending[m.TID] = ch
	s.mu.Unlock()
	out, _ := json.Marshal(m)
	s.c.Publish("thing/product/"+*dockSN+"/requests", 1, false, out).Wait()
	select {
	case r := <-ch:
		return r
	case <-time.After(15 * time.Second):
		log.Printf("request %s timed out", method)
		return msg{}
	}
}

func (s *sim) reply(topic string, req msg, data any) {
	b, _ := json.Marshal(data)
	out, _ := json.Marshal(msg{TID: req.TID, BID: req.BID, Timestamp: time.Now().UnixMilli(), Method: req.Method, Data: b})
	s.c.Publish(topic, 1, false, out).Wait()
}

func (s *sim) onServices(_ mqtt.Client, m mqtt.Message) {
	var req msg
	if json.Unmarshal(m.Payload(), &req) != nil {
		return
	}
	log.Printf("<- services %s %s", req.Method, string(req.Data))
	result := 0
	s.mu.Lock()
	needDebug := map[string]bool{"cover_open": true, "cover_close": true, "drone_open": true, "drone_close": true, "device_reboot": true, "charge_open": true, "charge_close": true}
	switch {
	case needDebug[req.Method] && !s.debug:
		result = 314000
	case req.Method == "debug_mode_open":
		s.debug, s.mode = true, 2
	case req.Method == "debug_mode_close":
		s.debug, s.mode = false, 0
	case req.Method == "cover_open":
		s.cover = 1
	case req.Method == "cover_close":
		s.cover = 0
	case req.Method == "flighttask_execute":
		var d struct {
			FlightID string `json:"flight_id"`
		}
		_ = json.Unmarshal(req.Data, &d)
		s.flight = d.FlightID
		go s.fly(d.FlightID)
	case req.Method == "return_home":
		s.flying = false
	case req.Method == "takeoff_to_point":
		s.flying, s.inDock, s.mode = true, 0, 4
	case strings.HasPrefix(req.Method, "camera_") || req.Method == "gimbal_reset":
		var d map[string]any
		_ = json.Unmarshal(req.Data, &d)
		f := func(k string) float64 { v, _ := d[k].(float64); return v }
		switch req.Method {
		case "gimbal_reset":
			switch int(f("reset_mode")) {
			case 0:
				s.pitch, s.yaw = 0, 0
			case 1:
				s.pitch, s.yaw = -90, 0
			case 2:
				s.yaw = 0
			case 3:
				s.pitch = -90
			}
		case "camera_aim":
			s.yaw += (f("x") - 0.5) * 80
			s.pitch = math.Max(-90, math.Min(30, s.pitch-(f("y")-0.5)*60))
		case "camera_mode_switch":
			s.camMode = int(f("camera_mode"))
		case "camera_recording_start":
			s.recording = 1
		case "camera_recording_stop":
			s.recording = 0
		case "camera_focal_length_set":
			s.zoom = f("zoom_factor")
		}
	}
	s.mu.Unlock()
	s.reply("thing/product/"+*dockSN+"/services_reply", req, map[string]any{"result": result, "output": map[string]any{"status": "ok"}})
	if result == 0 && strings.HasPrefix(req.Method, "cover_") {
		go func() {
			time.Sleep(time.Second)
			s.pub("thing/product/"+*dockSN+"/events", req.Method, map[string]any{"result": 0, "output": map[string]any{"status": "ok", "progress": map[string]any{"percent": 100, "step_key": "", "step_result": 0}}}, true)
		}()
	}
}

func (s *sim) fly(flightID string) {
	s.mu.Lock()
	s.flying, s.mode, s.inDock = true, 4, 0
	s.mu.Unlock()
	for p := 0; p <= 100; p += 20 {
		status := "in_progress"
		if p == 100 {
			status = "ok"
		}
		s.pub("thing/product/"+*dockSN+"/events", "flighttask_progress", map[string]any{
			"result": 0,
			"output": map[string]any{"ext": map[string]any{"flight_id": flightID, "current_waypoint_index": p / 20}, "progress": map[string]any{"current_step": 19, "percent": p}, "status": status},
		}, true)
		time.Sleep(2 * time.Second)
	}
	s.pub("thing/product/"+*dockSN+"/events", "file_upload_callback", map[string]any{
		"file": map[string]any{
			"object_key": "media/" + flightID + "/DJI_0001.JPG", "name": "DJI_0001.JPG", "path": flightID,
			"ext":      map[string]any{"flight_id": flightID, "drone_model_key": "0-91-0", "payload_model_key": "1-80-0", "is_original": true},
			"metadata": map[string]any{"shoot_position": map[string]any{"lat": 22.58, "lng": 113.94}, "absolute_altitude": 120.5, "relative_altitude": 100, "created_time": time.Now().Format(time.RFC3339)},
		},
	}, true)
	s.mu.Lock()
	s.flying, s.mode, s.inDock = false, 0, 1
	s.mu.Unlock()
}

func main() {
	flag.Parse()
	s := &sim{inDock: 1, pending: map[string]chan msg{}, zoom: 2}
	opts := mqtt.NewClientOptions().AddBroker(*broker).SetClientID("sim-" + *dockSN).SetUsername(*user).SetPassword(*pass).SetAutoReconnect(true)
	opts.OnConnect = func(c mqtt.Client) {
		c.Subscribe("thing/product/"+*dockSN+"/services", 1, s.onServices)
		c.Subscribe("thing/product/"+*dockSN+"/requests_reply", 1, func(_ mqtt.Client, m mqtt.Message) {
			var r msg
			if json.Unmarshal(m.Payload(), &r) == nil {
				s.mu.Lock()
				ch := s.pending[r.TID]
				delete(s.pending, r.TID)
				s.mu.Unlock()
				if ch != nil {
					ch <- r
				}
			}
		})
		c.Subscribe("sys/product/"+*dockSN+"/status_reply", 1, func(_ mqtt.Client, m mqtt.Message) { log.Printf("<- status_reply %s", m.Payload()) })
		c.Subscribe("thing/product/"+*dockSN+"/events_reply", 1, func(_ mqtt.Client, m mqtt.Message) {})
	}
	s.c = mqtt.NewClient(opts)
	if t := s.c.Connect(); t.Wait() && t.Error() != nil {
		log.Fatal(t.Error())
	}
	log.Printf("connected to %s as dock %s / drone %s", *broker, *dockSN, *droneSN)

	s.pub("sys/product/"+*dockSN+"/status", "update_topo", map[string]any{
		"domain": "3", "type": 2, "sub_type": 0, "device_secret": "x", "nonce": "x", "thing_version": "1.1.2",
		"sub_devices": []map[string]any{{"sn": *droneSN, "domain": "0", "type": 91, "sub_type": 0, "index": "A", "device_secret": "x", "nonce": "x", "thing_version": "1.1.2"}},
	}, false)

	for _, step := range []struct {
		method string
		data   any
	}{
		{"config", map[string]any{"config_type": "json", "config_scope": "product"}},
		{"airport_organization_get", map[string]any{"device_binding_code": *bindCode, "organization_id": *orgID}},
		{"airport_organization_bind", map[string]any{"bind_devices": []map[string]any{
			{"device_binding_code": *bindCode, "organization_id": *orgID, "device_callsign": "模拟机场", "sn": *dockSN, "device_model_key": "3-2-0"},
			{"device_binding_code": *bindCode, "organization_id": *orgID, "device_callsign": "模拟飞机", "sn": *droneSN, "device_model_key": "0-91-0"},
		}}},
		{"airport_bind_status", map[string]any{"devices": []map[string]any{{"sn": *dockSN}, {"sn": *droneSN}}}},
		{"storage_config_get", map[string]any{"module": 0}},
	} {
		r := s.request(step.method, step.data)
		log.Printf("<- requests_reply %s %s", step.method, string(r.Data))
	}

	s.pub("thing/product/"+*dockSN+"/state", "", map[string]any{
		"firmware_version": "10.01.1612",
		"live_capacity": map[string]any{"available_video_number": 3, "coexist_video_number_max": 2, "device_list": []map[string]any{
			{"sn": *dockSN, "available_video_number": 1, "coexist_video_number_max": 1, "camera_list": []map[string]any{
				{"camera_index": "165-0-7", "available_video_number": 1, "coexist_video_number_max": 1, "video_list": []map[string]any{{"video_index": "normal-0", "video_type": "normal"}}}}},
			{"sn": *droneSN, "available_video_number": 2, "coexist_video_number_max": 1, "camera_list": []map[string]any{
				{"camera_index": "81-0-0", "available_video_number": 2, "coexist_video_number_max": 1, "video_list": []map[string]any{{"video_index": "normal-0", "video_type": "normal", "switchable_video_types": []string{"wide", "zoom", "ir"}}}}}},
		}},
	}, false)
	s.pub("thing/product/"+*dockSN+"/events", "hms", map[string]any{"list": []map[string]any{
		{"level": 1, "module": 3, "in_the_sky": 0, "code": "0x16100083", "device_type": "0-91-0", "imminent": 0, "args": map[string]any{"component_index": 0, "sensor_index": 0}},
	}}, false)

	t := 0.0
	for range time.Tick(time.Second) {
		t += 1
		s.mu.Lock()
		mode, cover, inDock, flying := s.mode, s.cover, s.inDock, s.flying
		s.mu.Unlock()
		s.pub("thing/product/"+*dockSN+"/osd", "", map[string]any{
			"mode_code": mode, "cover_state": cover, "drone_in_dock": inDock, "latitude": 22.5797, "longitude": 113.9423, "height": 32.1,
			"environment_temperature": 24.5, "temperature": 26.1, "humidity": 60, "rainfall": 0, "wind_speed": 2.3,
			"network_state":      map[string]any{"type": 2, "quality": 4, "rate": 12000},
			"drone_charge_state": map[string]any{"state": 0, "capacity_percent": 96},
			"sub_device":         map[string]any{"device_sn": *droneSN, "device_model_key": "0-91-0", "device_online_status": 1, "device_paired": 1},
		}, false)
		dm := 0
		h := 0.0
		lat, lng := 22.5797, 113.9423
		if flying {
			dm, h = 5, 100
			lat += 0.001 * math.Sin(t/10)
			lng += 0.001 * math.Cos(t/10)
		}
		s.pub("thing/product/"+*droneSN+"/osd", "", map[string]any{
			"mode_code": dm, "latitude": lat, "longitude": lng, "height": h, "elevation": h, "horizontal_speed": map[bool]float64{true: 8, false: 0}[flying],
			"battery": map[string]any{"capacity_percent": 92, "remain_flight_time": 1800},
			"cameras": []map[string]any{{"payload_index": "89-0-0", "camera_mode": s.camMode, "recording_state": s.recording, "zoom_factor": s.zoom}},
			"89-0-0":  map[string]any{"gimbal_pitch": s.pitch, "gimbal_yaw": s.yaw, "gimbal_roll": 0, "payload_index": "89-0-0"},
		}, false)
		if int(t)%60 == 0 {
			fmt.Println("simulator alive", time.Now().Format(time.TimeOnly))
		}
	}
}
