// Package broker runs an optional embedded MQTT broker so a single binary is enough to attach docks.
package broker

import (
	"bytes"
	"log/slog"

	mqtt "github.com/mochi-mqtt/server/v2"
	"github.com/mochi-mqtt/server/v2/listeners"
	"github.com/mochi-mqtt/server/v2/packets"
)

// Credential is a username/password pair accepted by the broker.
type Credential struct{ Username, Password string }

type authHook struct {
	mqtt.HookBase
	creds func() []Credential
}

func (h *authHook) ID() string { return "dji-auth" }

func (h *authHook) Provides(b byte) bool {
	return bytes.Contains([]byte{mqtt.OnConnectAuthenticate, mqtt.OnACLCheck}, []byte{b})
}

func (h *authHook) OnConnectAuthenticate(cl *mqtt.Client, pk packets.Packet) bool {
	list := h.creds()
	if len(list) == 0 {
		return true
	}
	for _, c := range list {
		if c.Username == "" {
			continue
		}
		if string(pk.Connect.Username) == c.Username && string(pk.Connect.Password) == c.Password {
			return true
		}
	}
	return false
}

func (h *authHook) OnACLCheck(cl *mqtt.Client, topic string, write bool) bool { return true }

// Start launches the broker on tcpAddr (and wsAddr if not empty).
func Start(tcpAddr, wsAddr string, creds func() []Credential, log *slog.Logger) (*mqtt.Server, error) {
	srv := mqtt.New(&mqtt.Options{InlineClient: false, Logger: log.With("component", "broker")})
	if err := srv.AddHook(&authHook{creds: creds}, nil); err != nil {
		return nil, err
	}
	if err := srv.AddListener(listeners.NewTCP(listeners.Config{ID: "tcp", Address: tcpAddr})); err != nil {
		return nil, err
	}
	if wsAddr != "" {
		if err := srv.AddListener(listeners.NewWebsocket(listeners.Config{ID: "ws", Address: wsAddr})); err != nil {
			return nil, err
		}
	}
	go func() {
		if err := srv.Serve(); err != nil {
			log.Error("broker stopped", "err", err)
		}
	}()
	return srv, nil
}
