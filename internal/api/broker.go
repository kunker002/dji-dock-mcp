package api

import (
	"errors"
	"net/http"
	"regexp"
	"strings"

	"github.com/google/uuid"

	"github.com/kunker002/dji-dock-mcp/internal/broker"
	"github.com/kunker002/dji-dock-mcp/internal/store"
)

var mqttUserRe = regexp.MustCompile(`^[A-Za-z0-9_.@-]{2,64}$`)

type mqttUserIn struct {
	Username   string `json:"username"`
	Password   string `json:"password"`
	Role       string `json:"role"`
	AllowedSNs string `json:"allowed_sns"`
	Enabled    bool   `json:"enabled"`
	Remark     string `json:"remark"`
}

func normSNs(s string) string {
	parts := strings.FieldsFunc(s, func(r rune) bool { return r == ',' || r == ' ' || r == '\n' || r == ';' || r == '，' })
	return strings.Join(parts, ",")
}

func (s *Server) brokerRoutes(mux *http.ServeMux, a func(http.HandlerFunc) http.HandlerFunc) {
	need := func(h http.HandlerFunc) http.HandlerFunc {
		return a(func(w http.ResponseWriter, r *http.Request) {
			if s.broker == nil {
				fail(w, 400, errors.New("未启用内置 MQTT Broker（启动参数 -mqtt-embedded=false）"))
				return
			}
			h(w, r)
		})
	}

	mux.HandleFunc("GET /api/broker", a(func(w http.ResponseWriter, r *http.Request) {
		if s.broker == nil {
			writeJSON(w, 200, map[string]any{"enabled": false})
			return
		}
		writeJSON(w, 200, map[string]any{"enabled": true, "tcp_addr": s.broker.TCPAddr, "ws_addr": s.broker.WSAddr, "clients": len(s.broker.Clients())})
	}))

	mux.HandleFunc("GET /api/broker/users", need(func(w http.ResponseWriter, r *http.Request) {
		l, err := s.svc.St.ListMQTTUsers()
		respond(w, l, err)
	}))

	mux.HandleFunc("POST /api/broker/users", need(func(w http.ResponseWriter, r *http.Request) {
		var in mqttUserIn
		if err := decode(r, &in); err != nil {
			fail(w, 400, err)
			return
		}
		if !mqttUserRe.MatchString(in.Username) {
			fail(w, 400, errors.New("用户名为 2~64 位字母、数字或 _ . @ -"))
			return
		}
		if len(in.Password) < 6 {
			fail(w, 400, errors.New("密码至少 6 位"))
			return
		}
		if in.Role != "platform" {
			in.Role = "device"
		}
		salt, hash := broker.HashPassword(in.Password)
		u := &store.MQTTUser{ID: uuid.NewString(), Username: in.Username, Salt: salt, PasswordHash: hash, Role: in.Role,
			AllowedSNs: normSNs(in.AllowedSNs), Enabled: in.Enabled, Remark: in.Remark}
		if err := s.svc.St.CreateMQTTUser(u); err != nil {
			fail(w, 400, err)
			return
		}
		s.broker.Reload()
		writeJSON(w, 200, u)
	}))

	mux.HandleFunc("PUT /api/broker/users/{id}", need(func(w http.ResponseWriter, r *http.Request) {
		var in mqttUserIn
		if err := decode(r, &in); err != nil {
			fail(w, 400, err)
			return
		}
		u, err := s.svc.St.GetMQTTUser(r.PathValue("id"))
		if err != nil {
			respond(w, nil, err)
			return
		}
		if in.Password != "" {
			if len(in.Password) < 6 {
				fail(w, 400, errors.New("密码至少 6 位"))
				return
			}
			u.Salt, u.PasswordHash = broker.HashPassword(in.Password)
		}
		if in.Role != "platform" {
			in.Role = "device"
		}
		u.Role, u.AllowedSNs, u.Enabled, u.Remark = in.Role, normSNs(in.AllowedSNs), in.Enabled, in.Remark
		if err := s.svc.St.UpdateMQTTUser(u); err != nil {
			fail(w, 500, err)
			return
		}
		s.broker.Reload()
		// Force reconnection so new password / permissions take effect.
		if in.Password != "" || !in.Enabled {
			s.broker.KickUser(u.Username)
		}
		writeJSON(w, 200, u)
	}))

	mux.HandleFunc("DELETE /api/broker/users/{id}", need(func(w http.ResponseWriter, r *http.Request) {
		u, err := s.svc.St.GetMQTTUser(r.PathValue("id"))
		if err != nil {
			respond(w, nil, err)
			return
		}
		if err := s.svc.St.DeleteMQTTUser(u.ID); err != nil {
			fail(w, 500, err)
			return
		}
		s.broker.Reload()
		s.broker.KickUser(u.Username)
		writeJSON(w, 200, map[string]any{"ok": true})
	}))

	mux.HandleFunc("GET /api/broker/clients", need(func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, 200, s.broker.Clients())
	}))
	mux.HandleFunc("POST /api/broker/clients/{id}/kick", need(func(w http.ResponseWriter, r *http.Request) {
		respond(w, map[string]any{"ok": true}, s.broker.Kick(r.PathValue("id")))
	}))
}
