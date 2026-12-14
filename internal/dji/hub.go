package dji

import (
	"context"
	"errors"
	"log/slog"
	"sync"
	"time"
)

// Hub manages connections to several MQTT brokers at once.
type Hub struct {
	mu      sync.RWMutex
	gws     map[string]*Gateway
	cfgs    map[string]Config
	order   []string
	handler Handler
	log     *slog.Logger
}

func NewHub(h Handler, log *slog.Logger) *Hub {
	return &Hub{gws: map[string]*Gateway{}, cfgs: map[string]Config{}, handler: h, log: log}
}

// Sync connects new/changed brokers and disconnects removed ones.
func (h *Hub) Sync(cfgs []Config) {
	h.mu.Lock()
	defer h.mu.Unlock()
	want := map[string]Config{}
	h.order = h.order[:0]
	for _, c := range cfgs {
		want[c.ID] = c
		h.order = append(h.order, c.ID)
	}
	for id, g := range h.gws {
		if c, ok := want[id]; !ok || c != h.cfgs[id] {
			g.Close()
			delete(h.gws, id)
			delete(h.cfgs, id)
		}
	}
	for id, c := range want {
		if _, ok := h.gws[id]; ok {
			continue
		}
		g := NewGateway(h.handler, h.log.With("broker", c.Name))
		g.Connect(c)
		h.gws[id] = g
		h.cfgs[id] = c
	}
}

// BrokerStatus is shown in the admin console.
type BrokerStatus struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	BrokerURL string `json:"broker_url"`
	Status    string `json:"status"`
	Error     string `json:"error"`
}

func (h *Hub) Statuses() []BrokerStatus {
	h.mu.RLock()
	defer h.mu.RUnlock()
	out := []BrokerStatus{}
	for _, id := range h.order {
		g := h.gws[id]
		if g == nil {
			continue
		}
		st, e, url := g.Status()
		out = append(out, BrokerStatus{ID: id, Name: h.cfgs[id].Name, BrokerURL: url, Status: st, Error: e})
	}
	return out
}

// Summary returns an aggregated status: connected if every broker is connected.
func (h *Hub) Summary() (status string, connected, total int) {
	for _, s := range h.Statuses() {
		total++
		if s.Status == "connected" {
			connected++
		}
	}
	switch {
	case total == 0:
		return "disconnected", 0, 0
	case connected == total:
		return "connected", connected, total
	case connected > 0:
		return "partial", connected, total
	}
	return "disconnected", connected, total
}

var ErrNoBroker = errors.New("没有可用的 MQTT 连接")

// pick returns the gateway for brokerID, falling back to the first connected broker.
func (h *Hub) pick(brokerID string) (*Gateway, error) {
	h.mu.RLock()
	defer h.mu.RUnlock()
	if g := h.gws[brokerID]; g != nil {
		return g, nil
	}
	for _, id := range h.order {
		if g := h.gws[id]; g != nil && g.Connected() {
			return g, nil
		}
	}
	return nil, ErrNoBroker
}

func (h *Hub) Publish(brokerID, topic string, msg *Message) error {
	g, err := h.pick(brokerID)
	if err != nil {
		return err
	}
	return g.Publish(topic, msg)
}

func (h *Hub) CallService(ctx context.Context, brokerID, gatewaySN, method string, data any, timeout time.Duration) (*ServiceReply, error) {
	g, err := h.pick(brokerID)
	if err != nil {
		return nil, err
	}
	return g.CallService(ctx, gatewaySN, method, data, timeout)
}

func (h *Hub) Close() {
	h.mu.Lock()
	defer h.mu.Unlock()
	for id, g := range h.gws {
		g.Close()
		delete(h.gws, id)
	}
}
