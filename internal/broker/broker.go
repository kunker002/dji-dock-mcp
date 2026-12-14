// Package broker runs an optional embedded MQTT broker so a single binary is enough to attach docks.
package broker

import (
	"bytes"
	"context"
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"log/slog"
	"sort"
	"strings"
	"sync"
	"time"

	mqtt "github.com/mochi-mqtt/server/v2"
	"github.com/mochi-mqtt/server/v2/listeners"
	"github.com/mochi-mqtt/server/v2/packets"

	"github.com/kunker002/dji-dock-mcp/internal/store"
)

// Credential is a username/password pair with full access (used for the platform's own connection).
type Credential struct{ Username, Password string }

// HashPassword returns salt and hash for an MQTT user password.
func HashPassword(pw string) (salt, hash string) {
	b := make([]byte, 12)
	_, _ = rand.Read(b)
	salt = hex.EncodeToString(b)
	return salt, hashWith(pw, salt)
}

func hashWith(pw, salt string) string {
	k, _ := pbkdf2.Key(sha256.New, pw, []byte(salt), 10000, 32)
	return hex.EncodeToString(k)
}

type session struct {
	role    string
	allowed map[string]bool // nil = any SN; also caches approved sub-device SNs
}

// Broker wraps the mochi server with user management backed by the store.
type Broker struct {
	srv      *mqtt.Server
	st       *store.Store
	internal func() []Credential
	log      *slog.Logger

	mu       sync.RWMutex
	users    map[string]*store.MQTTUser // by username
	sessions map[string]session         // by client id
	since    map[string]int64           // client id -> connected at

	TCPAddr, WSAddr string
}

// ClientInfo describes a connected client.
type ClientInfo struct {
	ClientID    string `json:"client_id"`
	Username    string `json:"username"`
	Remote      string `json:"remote"`
	Listener    string `json:"listener"`
	Role        string `json:"role"`
	ConnectedAt int64  `json:"connected_at"`
}

// Reload refreshes the user cache from the store (call after changes).
func (b *Broker) Reload() {
	list, err := b.st.ListMQTTUsers()
	if err != nil {
		b.log.Error("load mqtt users", "err", err)
		return
	}
	m := map[string]*store.MQTTUser{}
	for _, u := range list {
		m[u.Username] = u
	}
	b.mu.Lock()
	b.users = m
	b.mu.Unlock()
}

func parseSNs(s string) map[string]bool {
	var out map[string]bool
	for _, p := range strings.FieldsFunc(s, func(r rune) bool { return r == ',' || r == ' ' || r == '\n' || r == ';' }) {
		if out == nil {
			out = map[string]bool{}
		}
		out[p] = true
	}
	return out
}

func (b *Broker) authenticate(clientID, user, pass string) bool {
	for _, c := range b.internal() {
		if c.Username != "" && c.Username == user && subtle.ConstantTimeCompare([]byte(c.Password), []byte(pass)) == 1 {
			b.mu.Lock()
			b.sessions[clientID] = session{role: "platform"}
			b.mu.Unlock()
			return true
		}
	}
	b.mu.RLock()
	u := b.users[user]
	b.mu.RUnlock()
	if u == nil || !u.Enabled || subtle.ConstantTimeCompare([]byte(hashWith(pass, u.Salt)), []byte(u.PasswordHash)) != 1 {
		b.log.Warn("mqtt auth failed", "client", clientID, "username", user)
		return false
	}
	sess := session{role: u.Role}
	if u.Role != "platform" {
		sess.allowed = parseSNs(u.AllowedSNs)
	}
	b.mu.Lock()
	b.sessions[clientID] = sess
	b.mu.Unlock()
	go b.st.TouchMQTTUser(u.ID)
	return true
}

// topicSN extracts the SN from thing/product/{sn}/... or sys/product/{sn}/...
func topicSN(topic string) string {
	p := strings.SplitN(topic, "/", 4)
	if len(p) >= 3 && p[1] == "product" {
		return p[2]
	}
	return ""
}

func (b *Broker) acl(clientID, topic string) bool {
	b.mu.RLock()
	sess, ok := b.sessions[clientID]
	var allowed bool
	sn := topicSN(topic)
	if ok && sess.allowed != nil {
		allowed = sess.allowed[sn]
	}
	b.mu.RUnlock()
	if !ok {
		return false
	}
	if sess.role == "platform" || sess.allowed == nil || allowed {
		return true
	}
	if sn == "" || sn == "+" || sn == "#" {
		b.log.Warn("mqtt acl denied", "client", clientID, "topic", topic)
		return false
	}
	// Sub-devices (e.g. the aircraft in a dock) publish under their own SN; allow them if their gateway is allowed.
	if d, err := b.st.GetDevice(sn); err == nil && d.GatewaySN != "" && d.GatewaySN != sn {
		b.mu.Lock()
		cur := b.sessions[clientID]
		ok := cur.allowed != nil && cur.allowed[d.GatewaySN]
		if ok {
			cur.allowed[sn] = true
		}
		b.mu.Unlock()
		if ok {
			return true
		}
	}
	b.log.Warn("mqtt acl denied", "client", clientID, "topic", topic)
	return false
}

type hook struct {
	mqtt.HookBase
	b *Broker
}

func (h *hook) ID() string { return "dji-auth" }

func (h *hook) Provides(b byte) bool {
	return bytes.Contains([]byte{mqtt.OnConnectAuthenticate, mqtt.OnACLCheck, mqtt.OnSessionEstablished, mqtt.OnDisconnect}, []byte{b})
}

func (h *hook) OnConnectAuthenticate(cl *mqtt.Client, pk packets.Packet) bool {
	return h.b.authenticate(cl.ID, string(pk.Connect.Username), string(pk.Connect.Password))
}

func (h *hook) OnACLCheck(cl *mqtt.Client, topic string, write bool) bool {
	return h.b.acl(cl.ID, topic)
}

func (h *hook) OnSessionEstablished(cl *mqtt.Client, pk packets.Packet) {
	h.b.mu.Lock()
	h.b.since[cl.ID] = time.Now().UnixMilli()
	h.b.mu.Unlock()
}

func (h *hook) OnDisconnect(cl *mqtt.Client, err error, expire bool) {
	h.b.mu.Lock()
	delete(h.b.since, cl.ID)
	delete(h.b.sessions, cl.ID)
	h.b.mu.Unlock()
}

// Start launches the broker on tcpAddr (and wsAddr if not empty).
// internal returns credentials with full access (the platform's own connections).
func Start(tcpAddr, wsAddr string, st *store.Store, internal func() []Credential, log *slog.Logger) (*Broker, error) {
	b := &Broker{st: st, internal: internal, log: log, users: map[string]*store.MQTTUser{}, sessions: map[string]session{},
		since: map[string]int64{}, TCPAddr: tcpAddr, WSAddr: wsAddr}
	b.Reload()
	// mochi logs whole packets at WARN on ACL failures; only keep its errors.
	b.srv = mqtt.New(&mqtt.Options{InlineClient: false, Logger: slog.New(minLevel{log.Handler(), slog.LevelError}).With("component", "broker")})
	if err := b.srv.AddHook(&hook{b: b}, nil); err != nil {
		return nil, err
	}
	if err := b.srv.AddListener(listeners.NewTCP(listeners.Config{ID: "tcp", Address: tcpAddr})); err != nil {
		return nil, err
	}
	if wsAddr != "" {
		if err := b.srv.AddListener(listeners.NewWebsocket(listeners.Config{ID: "ws", Address: wsAddr})); err != nil {
			return nil, err
		}
	}
	go func() {
		if err := b.srv.Serve(); err != nil {
			log.Error("broker stopped", "err", err)
		}
	}()
	return b, nil
}

// Clients lists connected clients.
func (b *Broker) Clients() []ClientInfo {
	out := []ClientInfo{}
	b.mu.RLock()
	defer b.mu.RUnlock()
	for id, cl := range b.srv.Clients.GetAll() {
		if cl.Closed() || cl.Net.Inline {
			continue
		}
		out = append(out, ClientInfo{ClientID: id, Username: string(cl.Properties.Username), Remote: cl.Net.Remote,
			Listener: cl.Net.Listener, Role: b.sessions[id].role, ConnectedAt: b.since[id]})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ConnectedAt > out[j].ConnectedAt })
	return out
}

// Kick disconnects a client.
func (b *Broker) Kick(clientID string) error {
	cl, ok := b.srv.Clients.Get(clientID)
	if !ok {
		return errors.New("客户端不在线")
	}
	cl.Stop(errors.New("kicked by admin"))
	return nil
}

// KickUser disconnects every client logged in as username.
func (b *Broker) KickUser(username string) {
	for _, cl := range b.srv.Clients.GetAll() {
		if string(cl.Properties.Username) == username {
			cl.Stop(errors.New("account changed"))
		}
	}
}

func (b *Broker) Close() { _ = b.srv.Close() }

type minLevel struct {
	slog.Handler
	min slog.Level
}

func (m minLevel) Enabled(ctx context.Context, l slog.Level) bool {
	return l >= m.min && m.Handler.Enabled(ctx, l)
}
