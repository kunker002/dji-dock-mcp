// Package api implements the admin console HTTP API and serves the web UI.
package api

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/kunker002/dji-dock-mcp/internal/broker"
	"github.com/kunker002/dji-dock-mcp/internal/mcpserver"
	"github.com/kunker002/dji-dock-mcp/internal/service"
	"github.com/kunker002/dji-dock-mcp/internal/settings"
	"github.com/kunker002/dji-dock-mcp/internal/store"
)

type Server struct {
	svc     *service.Service
	mcp     *mcpserver.Server
	web     fs.FS
	version string
	info    map[string]any
	broker  *broker.Broker
}

// New creates the API server. web may be nil (API only). info is extra runtime info shown on the overview.
func New(svc *service.Service, m *mcpserver.Server, web fs.FS, version string, info map[string]any, b *broker.Broker) *Server {
	return &Server{svc: svc, mcp: m, web: web, version: version, info: info, broker: b}
}

type ctxUser struct{}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

func fail(w http.ResponseWriter, code int, err error) {
	writeJSON(w, code, map[string]any{"error": err.Error()})
}

func decode(r *http.Request, v any) error {
	return json.NewDecoder(http.MaxBytesReader(nil, r.Body, 4<<20)).Decode(v)
}

func (s *Server) actor(r *http.Request) service.Actor {
	u, _ := r.Context().Value(ctxUser{}).(string)
	return service.Actor{Source: "admin", Name: u}
}

func (s *Server) authed(h http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		tok := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
		user, ok := s.verifyToken(tok)
		if !ok {
			fail(w, http.StatusUnauthorized, errors.New("未登录或登录已过期"))
			return
		}
		h(w, r.WithContext(context.WithValue(r.Context(), ctxUser{}, user)))
	}
}

// Handler builds the full HTTP handler.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	a := s.authed

	mux.HandleFunc("POST /api/login", s.login)
	mux.HandleFunc("GET /api/me", a(func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, 200, map[string]any{"username": s.actor(r).Name})
	}))
	mux.HandleFunc("POST /api/password", a(s.changePassword))
	mux.HandleFunc("GET /api/overview", a(s.overview))

	mux.HandleFunc("GET /api/settings", a(s.getSettings))
	mux.HandleFunc("PUT /api/settings/{section}", a(s.putSettings))
	mux.HandleFunc("POST /api/oss/test", a(s.testOSS))

	mux.HandleFunc("GET /api/devices", a(func(w http.ResponseWriter, r *http.Request) {
		l, err := s.svc.ListDevices(r.URL.Query().Get("online") == "1")
		respond(w, l, err)
	}))
	mux.HandleFunc("GET /api/devices/{sn}", a(func(w http.ResponseWriter, r *http.Request) {
		d, err := s.svc.GetDevice(r.PathValue("sn"), true)
		respond(w, d, err)
	}))
	mux.HandleFunc("PUT /api/devices/{sn}", a(func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Nickname string `json:"nickname"`
			Bound    *bool  `json:"bound"`
		}
		if err := decode(r, &in); err != nil {
			fail(w, 400, err)
			return
		}
		in.Nickname = strings.TrimSpace(in.Nickname)
		if in.Nickname != "" && s.svc.St.AliasTaken(r.PathValue("sn"), in.Nickname) {
			fail(w, 400, errors.New("别名已被其他设备使用"))
			return
		}
		respond(w, map[string]any{"ok": true}, s.svc.SetDeviceMeta(r.PathValue("sn"), in.Nickname, in.Bound))
	}))
	mux.HandleFunc("DELETE /api/devices/{sn}", a(func(w http.ResponseWriter, r *http.Request) {
		respond(w, map[string]any{"ok": true}, s.svc.St.DeleteDevice(r.PathValue("sn")))
	}))
	mux.HandleFunc("GET /api/devices/{sn}/cameras", a(func(w http.ResponseWriter, r *http.Request) {
		c, err := s.svc.Cameras(r.PathValue("sn"))
		respond(w, c, err)
	}))
	mux.HandleFunc("POST /api/devices/{sn}/control", a(func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Action string         `json:"action"`
			Data   map[string]any `json:"data"`
		}
		if err := decode(r, &in); err != nil {
			fail(w, 400, err)
			return
		}
		rep, err := s.svc.DockControl(r.Context(), s.actor(r), r.PathValue("sn"), in.Action, in.Data)
		respond(w, rep, err)
	}))
	mux.HandleFunc("POST /api/devices/{sn}/command", a(func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Method string         `json:"method"`
			Data   map[string]any `json:"data"`
		}
		if err := decode(r, &in); err != nil || in.Method == "" {
			fail(w, 400, errors.New("method 不能为空"))
			return
		}
		rep, err := s.svc.CallService(r.Context(), s.actor(r), r.PathValue("sn"), in.Method, in.Data)
		if err != nil && rep != nil {
			writeJSON(w, 200, map[string]any{"reply": rep, "error": err.Error()})
			return
		}
		respond(w, map[string]any{"reply": rep}, err)
	}))

	mux.HandleFunc("GET /api/devices/{sn}/params", a(func(w http.ResponseWriter, r *http.Request) {
		p, err := s.svc.GetDockParams(r.PathValue("sn"))
		respond(w, map[string]any{"params": p, "defaults": service.DefaultDockParams()}, err)
	}))
	mux.HandleFunc("PUT /api/devices/{sn}/params", a(func(w http.ResponseWriter, r *http.Request) {
		var p service.DockParams
		if err := decode(r, &p); err != nil {
			fail(w, 400, err)
			return
		}
		respond(w, map[string]any{"ok": true}, s.svc.SaveDockParams(r.PathValue("sn"), p))
	}))
	mux.HandleFunc("GET /api/devices/{sn}/flight-status", a(func(w http.ResponseWriter, r *http.Request) {
		st, err := s.svc.FlightStatus(r.PathValue("sn"))
		respond(w, st, err)
	}))
	mux.HandleFunc("POST /api/devices/{sn}/authority", a(func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			PayloadIndex string `json:"payload_index"`
		}
		_ = decode(r, &in)
		respond(w, map[string]any{"ok": true}, s.svc.GrabAuthority(r.Context(), s.actor(r), r.PathValue("sn"), in.PayloadIndex))
	}))
	mux.HandleFunc("POST /api/devices/{sn}/flyto", a(func(w http.ResponseWriter, r *http.Request) {
		var in service.TakeoffInput
		if err := decode(r, &in); err != nil {
			fail(w, 400, err)
			return
		}
		out, err := s.svc.FlyToPoint(r.Context(), s.actor(r), r.PathValue("sn"), in.Latitude, in.Longitude, in.Height, in.AbsoluteHeight, in.MaxSpeed)
		respond(w, out, err)
	}))
	mux.HandleFunc("GET /api/devices/{sn}/payloads", a(func(w http.ResponseWriter, r *http.Request) {
		ps, err := s.svc.Payloads(r.PathValue("sn"))
		respond(w, ps, err)
	}))
	mux.HandleFunc("POST /api/devices/{sn}/camera", a(func(w http.ResponseWriter, r *http.Request) {
		var in service.CameraInput
		if err := decode(r, &in); err != nil {
			fail(w, 400, err)
			return
		}
		out, err := s.svc.CameraControl(r.Context(), s.actor(r), r.PathValue("sn"), in)
		respond(w, out, err)
	}))
	mux.HandleFunc("POST /api/devices/{sn}/flyto-stop", a(func(w http.ResponseWriter, r *http.Request) {
		respond(w, map[string]any{"ok": true}, s.svc.FlyToPointStop(r.Context(), s.actor(r), r.PathValue("sn")))
	}))
	mux.HandleFunc("POST /api/devices/{sn}/takeoff", a(func(w http.ResponseWriter, r *http.Request) {
		var in service.TakeoffInput
		if err := decode(r, &in); err != nil {
			fail(w, 400, err)
			return
		}
		in.DockSN = r.PathValue("sn")
		out, err := s.svc.TakeoffToPoint(r.Context(), s.actor(r), in)
		respond(w, out, err)
	}))
	s.brokerRoutes(mux, a)
	mux.HandleFunc("GET /api/mqtt/status", a(func(w http.ResponseWriter, r *http.Request) { writeJSON(w, 200, s.svc.Hub.Statuses()) }))
	mux.HandleFunc("GET /api/geo/search", a(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		res, err := s.svc.SearchPlace(r.Context(), q.Get("keyword"), q.Get("city"), qint(r, "limit", 15))
		respond(w, res, err)
	}))
	mux.HandleFunc("GET /api/geo/geocode", a(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		res, err := s.svc.Geocode(r.Context(), q.Get("address"), q.Get("city"))
		respond(w, res, err)
	}))
	mux.HandleFunc("GET /api/geo/regeo", a(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		lat, err1 := strconv.ParseFloat(q.Get("lat"), 64)
		lng, err2 := strconv.ParseFloat(q.Get("lng"), 64)
		if err1 != nil || err2 != nil {
			fail(w, 400, errors.New("lat/lng 不合法"))
			return
		}
		res, err := s.svc.ReverseGeocode(r.Context(), lat, lng)
		respond(w, res, err)
	}))

	mux.HandleFunc("GET /api/live", a(func(w http.ResponseWriter, r *http.Request) { writeJSON(w, 200, s.svc.Lives()) }))
	mux.HandleFunc("POST /api/live/start", a(func(w http.ResponseWriter, r *http.Request) {
		var in service.StartLiveInput
		if err := decode(r, &in); err != nil {
			fail(w, 400, err)
			return
		}
		l, err := s.svc.StartLive(r.Context(), s.actor(r), in)
		respond(w, l, err)
	}))
	mux.HandleFunc("POST /api/live/stop", a(func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			SN, CameraIndex, VideoIndex string
		}
		if err := decode(r, &in); err != nil {
			fail(w, 400, err)
			return
		}
		respond(w, map[string]any{"ok": true}, s.svc.StopLive(r.Context(), s.actor(r), in.SN, in.CameraIndex, in.VideoIndex))
	}))
	mux.HandleFunc("POST /api/live/quality", a(func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			SN           string `json:"sn"`
			CameraIndex  string `json:"camera_index"`
			VideoIndex   string `json:"video_index"`
			VideoQuality int    `json:"video_quality"`
		}
		if err := decode(r, &in); err != nil {
			fail(w, 400, err)
			return
		}
		respond(w, map[string]any{"ok": true}, s.svc.SetLiveQuality(r.Context(), s.actor(r), in.SN, in.CameraIndex, in.VideoIndex, in.VideoQuality))
	}))

	mux.HandleFunc("GET /api/waylines", a(func(w http.ResponseWriter, r *http.Request) {
		l, err := s.svc.St.ListWaylines()
		respond(w, l, err)
	}))
	mux.HandleFunc("POST /api/waylines", a(s.uploadWayline))
	mux.HandleFunc("DELETE /api/waylines/{id}", a(func(w http.ResponseWriter, r *http.Request) {
		respond(w, map[string]any{"ok": true}, s.svc.DeleteWayline(r.PathValue("id")))
	}))

	mux.HandleFunc("GET /api/tasks", a(func(w http.ResponseWriter, r *http.Request) {
		l, err := s.svc.St.ListFlightTasks(r.URL.Query().Get("dock_sn"), qint(r, "limit", 100))
		respond(w, l, err)
	}))
	mux.HandleFunc("POST /api/tasks", a(func(w http.ResponseWriter, r *http.Request) {
		var in service.CreateTaskInput
		if err := decode(r, &in); err != nil {
			fail(w, 400, err)
			return
		}
		t, err := s.svc.CreateFlightTask(r.Context(), s.actor(r), in)
		respond(w, t, err)
	}))
	mux.HandleFunc("POST /api/tasks/control", a(func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			DockSN    string   `json:"dock_sn"`
			Action    string   `json:"action"`
			FlightIDs []string `json:"flight_ids"`
		}
		if err := decode(r, &in); err != nil {
			fail(w, 400, err)
			return
		}
		respond(w, map[string]any{"ok": true}, s.svc.FlightControl(r.Context(), s.actor(r), in.DockSN, in.Action, in.FlightIDs))
	}))

	mux.HandleFunc("GET /api/media", a(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		l, err := s.svc.MediaWithURL(q.Get("gateway_sn"), q.Get("flight_id"), qint(r, "limit", 200))
		respond(w, l, err)
	}))
	mux.HandleFunc("GET /api/hms", a(func(w http.ResponseWriter, r *http.Request) {
		l, err := s.svc.St.ListHMS(r.URL.Query().Get("gateway_sn"), qint(r, "min_level", 0), qint(r, "limit", 200))
		respond(w, l, err)
	}))
	mux.HandleFunc("GET /api/events", a(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		writeJSON(w, 200, s.svc.RecentEvents(q.Get("gateway_sn"), q.Get("method"), qint(r, "limit", 100)))
	}))
	mux.HandleFunc("GET /api/audit", a(func(w http.ResponseWriter, r *http.Request) {
		l, err := s.svc.St.ListAudit(qint(r, "limit", 200))
		respond(w, l, err)
	}))

	mux.HandleFunc("GET /api/mcp-keys", a(func(w http.ResponseWriter, r *http.Request) {
		l, err := s.svc.St.ListMCPKeys()
		respond(w, l, err)
	}))
	mux.HandleFunc("POST /api/mcp-keys", a(s.createKey))
	mux.HandleFunc("PUT /api/mcp-keys/{id}", a(func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Enabled bool `json:"enabled"`
		}
		if err := decode(r, &in); err != nil {
			fail(w, 400, err)
			return
		}
		respond(w, map[string]any{"ok": true}, s.svc.St.SetMCPKeyEnabled(r.PathValue("id"), in.Enabled))
	}))
	mux.HandleFunc("DELETE /api/mcp-keys/{id}", a(func(w http.ResponseWriter, r *http.Request) {
		respond(w, map[string]any{"ok": true}, s.svc.St.DeleteMCPKey(r.PathValue("id")))
	}))

	// Public: wayline downloads for docks (IDs are unguessable UUIDs).
	mux.HandleFunc("GET /files/waylines/{file}", s.downloadWayline)
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) { writeJSON(w, 200, map[string]any{"ok": true}) })

	mux.Handle("/mcp", s.mcp.Handler())
	mux.Handle("/mcp/", s.mcp.Handler())

	if s.web != nil {
		mux.Handle("/", spaHandler(s.web))
	}
	return mux
}

func respond(w http.ResponseWriter, v any, err error) {
	switch {
	case err == nil:
		writeJSON(w, 200, v)
	case errors.Is(err, store.ErrNotFound), errors.Is(err, service.ErrDeviceNotFound):
		fail(w, 404, err)
	default:
		fail(w, 400, err)
	}
}

func qint(r *http.Request, k string, def int) int {
	if v, err := strconv.Atoi(r.URL.Query().Get(k)); err == nil {
		return v
	}
	return def
}

func (s *Server) login(w http.ResponseWriter, r *http.Request) {
	var in struct{ Username, Password string }
	if err := decode(r, &in); err != nil {
		fail(w, 400, err)
		return
	}
	adm, err := s.admin()
	if err != nil {
		fail(w, 500, err)
		return
	}
	if in.Username != adm.Username || subtle.ConstantTimeCompare([]byte(hashPassword(in.Password, adm.Salt)), []byte(adm.Hash)) != 1 {
		time.Sleep(500 * time.Millisecond)
		fail(w, 401, errors.New("用户名或密码错误"))
		return
	}
	writeJSON(w, 200, map[string]any{"token": s.issueToken(adm), "username": adm.Username})
}

func (s *Server) changePassword(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Old string `json:"old_password"`
		New string `json:"new_password"`
	}
	if err := decode(r, &in); err != nil {
		fail(w, 400, err)
		return
	}
	adm, _ := s.admin()
	if hashPassword(in.Old, adm.Salt) != adm.Hash {
		fail(w, 400, errors.New("原密码错误"))
		return
	}
	if len(in.New) < 8 {
		fail(w, 400, errors.New("新密码至少 8 位"))
		return
	}
	respond(w, map[string]any{"ok": true}, ResetAdminPassword(s.svc.St, in.New))
}

func (s *Server) overview(w http.ResponseWriter, r *http.Request) {
	devs, _ := s.svc.ListDevices(false)
	counts := map[string]int{}
	for _, d := range devs {
		counts[d.Kind+"_total"]++
		if d.Online {
			counts[d.Kind+"_online"]++
		}
	}
	st, conn, total := s.svc.Hub.Summary()
	tasks, _ := s.svc.St.ListFlightTasks("", 5)
	writeJSON(w, 200, map[string]any{
		"version": s.version,
		"mqtt":    map[string]any{"status": st, "connected": conn, "total": total, "brokers": s.svc.Hub.Statuses()},
		"counts":  counts,
		"lives":   len(s.svc.Lives()),
		"tasks":   tasks,
		"runtime": s.info,
		"amap":    s.svc.Settings.Get().Map.AmapKey != "",
		"mcp_url": strings.TrimRight(s.svc.Settings.Get().Platform.PublicBaseURL, "/") + "/mcp",
	})
}

// ---- settings (secrets are masked) ----

const mask = "******"

func maskStr(v string) string {
	if v == "" {
		return ""
	}
	return mask
}

func keep(newV, oldV string) string {
	if newV == mask {
		return oldV
	}
	return newV
}

func masked(a settings.All) settings.All {
	a.Platform.AppKey = maskStr(a.Platform.AppKey)
	a.Platform.AppLicense = maskStr(a.Platform.AppLicense)
	brokers := make([]settings.MQTTBroker, len(a.MQTT.Brokers))
	for i, b := range a.MQTT.Brokers {
		b.Password = maskStr(b.Password)
		brokers[i] = b
	}
	a.MQTT.Brokers = brokers
	a.Map.AmapKey = maskStr(a.Map.AmapKey)
	a.Map.AmapSecret = maskStr(a.Map.AmapSecret)
	a.OSS.SecretKey = maskStr(a.OSS.SecretKey)
	a.Live.GBAgentPwd = maskStr(a.Live.GBAgentPwd)
	return a
}

func (s *Server) getSettings(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, 200, masked(s.svc.Settings.Get()))
}

var urlRe = regexp.MustCompile(`^(tcp|ssl|tls|ws|wss|mqtt|mqtts)://`)

func (s *Server) putSettings(w http.ResponseWriter, r *http.Request) {
	sec := r.PathValue("section")
	body := json.RawMessage{}
	if err := decode(r, &body); err != nil {
		fail(w, 400, err)
		return
	}
	next, err := s.svc.Settings.UpdateE(func(a *settings.All) (verr error) {
		switch sec {
		case "platform":
			var v settings.Platform
			if verr = json.Unmarshal(body, &v); verr != nil {
				return
			}
			v.AppKey, v.AppLicense = keep(v.AppKey, a.Platform.AppKey), keep(v.AppLicense, a.Platform.AppLicense)
			a.Platform = v
		case "mqtt":
			var v settings.MQTT
			if verr = json.Unmarshal(body, &v); verr != nil {
				return
			}
			if len(v.Brokers) == 0 {
				verr = errors.New("至少需要配置一个 MQTT Broker")
				return
			}
			old := map[string]settings.MQTTBroker{}
			for _, b := range a.MQTT.Brokers {
				old[b.ID] = b
			}
			seen := map[string]bool{}
			for i := range v.Brokers {
				b := &v.Brokers[i]
				if b.ID == "" {
					b.ID = randHex(4)
				}
				if seen[b.ID] {
					verr = errors.New("Broker ID 重复: " + b.ID)
					return
				}
				seen[b.ID] = true
				if strings.TrimSpace(b.Name) == "" {
					b.Name = b.ID
				}
				if !urlRe.MatchString(b.BrokerURL) {
					verr = errors.New(b.Name + ": 地址需以 tcp:// ssl:// ws:// wss:// 开头")
					return
				}
				b.Password = keep(b.Password, old[b.ID].Password)
			}
			v.BrokerURL, v.Username, v.Password, v.ClientID = "", "", "", ""
			v.DeviceUsername, v.DevicePassword = "", ""
			a.MQTT = v
		case "live":
			var v settings.Live
			if verr = json.Unmarshal(body, &v); verr != nil {
				return
			}
			v.GBAgentPwd = keep(v.GBAgentPwd, a.Live.GBAgentPwd)
			a.Live = v
		case "oss":
			var v settings.OSS
			if verr = json.Unmarshal(body, &v); verr != nil {
				return
			}
			if v.Provider != "ali" && v.Provider != "aws" && v.Provider != "minio" {
				verr = errors.New("provider 仅支持 ali / aws / minio")
				return
			}
			v.SecretKey = keep(v.SecretKey, a.OSS.SecretKey)
			a.OSS = v
		case "map":
			var v settings.Map
			if verr = json.Unmarshal(body, &v); verr != nil {
				return
			}
			v.AmapKey, v.AmapSecret = keep(v.AmapKey, a.Map.AmapKey), keep(v.AmapSecret, a.Map.AmapSecret)
			a.Map = v
		case "mcp":
			var v settings.MCP
			if verr = json.Unmarshal(body, &v); verr != nil {
				return
			}
			a.MCP = v
		default:
			verr = errors.New("未知的配置分组")
		}
		return verr
	})
	respond(w, masked(next), err)
}

func (s *Server) testOSS(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
	defer cancel()
	s.svc.OSS.Invalidate()
	sc, err := s.svc.OSS.StorageConfig(ctx, s.svc.Settings.Get().OSS)
	if err != nil {
		fail(w, 400, err)
		return
	}
	sc.Credentials.AccessKeySecret = maskStr(sc.Credentials.AccessKeySecret)
	if len(sc.Credentials.SecurityToken) > 16 {
		sc.Credentials.SecurityToken = sc.Credentials.SecurityToken[:16] + "..."
	}
	writeJSON(w, 200, sc)
}

// ---- waylines ----

func (s *Server) uploadWayline(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 200<<20)
	f, hdr, err := r.FormFile("file")
	if err != nil {
		fail(w, 400, errors.New("请上传 file 字段 (KMZ)"))
		return
	}
	defer f.Close()
	if !strings.EqualFold(filepath.Ext(hdr.Filename), ".kmz") {
		fail(w, 400, errors.New("仅支持 .kmz 航线文件"))
		return
	}
	wl, err := s.svc.SaveWayline(r.FormValue("name"), hdr.Filename, r.FormValue("remark"), f)
	respond(w, wl, err)
}

var waylineFileRe = regexp.MustCompile(`^([0-9a-f-]{36})\.kmz$`)

func (s *Server) downloadWayline(w http.ResponseWriter, r *http.Request) {
	m := waylineFileRe.FindStringSubmatch(r.PathValue("file"))
	if m == nil {
		http.NotFound(w, r)
		return
	}
	wl, err := s.svc.St.GetWayline(m[1])
	if err != nil {
		http.NotFound(w, r)
		return
	}
	p := filepath.Join(s.svc.WaylineDir(), wl.ID+".kmz")
	if _, err := os.Stat(p); err != nil {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "application/vnd.google-earth.kmz")
	w.Header().Set("Content-Disposition", `attachment; filename="`+wl.ID+`.kmz"`)
	http.ServeFile(w, r, p)
}

// ---- MCP keys ----

func (s *Server) createKey(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Name string `json:"name"`
	}
	if err := decode(r, &in); err != nil || strings.TrimSpace(in.Name) == "" {
		fail(w, 400, errors.New("请填写名称"))
		return
	}
	raw := "dmcp_" + randHex(24)
	k := &store.MCPKey{ID: uuid.NewString(), Name: in.Name, KeyPrefix: raw[:12], Enabled: true}
	if err := s.svc.St.CreateMCPKey(k, mcpserver.HashKey(raw)); err != nil {
		fail(w, 500, err)
		return
	}
	writeJSON(w, 200, map[string]any{"key": raw, "item": k})
}

// ---- static SPA ----

func spaHandler(web fs.FS) http.Handler {
	files := http.FileServer(http.FS(web))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p := strings.TrimPrefix(r.URL.Path, "/")
		if p == "" {
			p = "index.html"
		}
		if _, err := fs.Stat(web, p); err != nil {
			// Unknown path: serve index.html for client-side routing.
			r2 := r.Clone(r.Context())
			r2.URL.Path = "/"
			files.ServeHTTP(w, r2)
			return
		}
		if strings.HasPrefix(p, "assets/") {
			w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
		}
		files.ServeHTTP(w, r)
	})
}
