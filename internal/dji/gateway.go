package dji

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"time"

	mqtt "github.com/eclipse/paho.mqtt.golang"
)

// Handler receives inbound device messages. brokerID identifies the broker the message arrived on.
type Handler interface {
	HandleMessage(brokerID, kind, sn, suffix string, msg *Message, raw []byte)
}

// Gateway owns the MQTT connection to the broker the devices are attached to.
type Gateway struct {
	mu      sync.RWMutex
	client  mqtt.Client
	cfg     Config
	handler Handler
	pending sync.Map // tid -> chan *Message
	log     *slog.Logger
	status  string
	lastErr string
}

type Config struct {
	ID        string
	Name      string
	BrokerURL string
	Username  string
	Password  string
	ClientID  string
}

func NewGateway(h Handler, log *slog.Logger) *Gateway {
	return &Gateway{handler: h, log: log, status: "disconnected"}
}

var subscriptions = []string{
	"thing/product/+/osd",
	"thing/product/+/state",
	"thing/product/+/services_reply",
	"thing/product/+/events",
	"thing/product/+/requests",
	"thing/product/+/property/set_reply",
	"thing/product/+/drc/up",
	"sys/product/+/status",
}

// Connect (re)connects using cfg. It returns quickly; connection retries happen in the background.
func (g *Gateway) Connect(cfg Config) {
	g.mu.Lock()
	if g.client != nil {
		g.client.Disconnect(200)
	}
	g.cfg = cfg
	g.status = "connecting"
	g.lastErr = ""
	clientID := cfg.ClientID
	if clientID == "" {
		clientID = "dji-dock-mcp"
	}
	opts := mqtt.NewClientOptions().
		AddBroker(cfg.BrokerURL).
		SetClientID(fmt.Sprintf("%s-%d", clientID, time.Now().UnixNano()%100000)).
		SetUsername(cfg.Username).
		SetPassword(cfg.Password).
		SetAutoReconnect(true).
		SetConnectRetry(true).
		SetConnectRetryInterval(5 * time.Second).
		SetMaxReconnectInterval(30 * time.Second).
		SetKeepAlive(30 * time.Second).
		SetCleanSession(true).
		SetOrderMatters(false)
	opts.OnConnect = func(c mqtt.Client) {
		filters := map[string]byte{}
		for _, s := range subscriptions {
			filters[s] = 1
		}
		tok := c.SubscribeMultiple(filters, g.onMessage)
		tok.WaitTimeout(10 * time.Second)
		g.setStatus("connected", "")
		if err := tok.Error(); err != nil {
			g.setStatus("connected", "subscribe: "+err.Error())
		}
		g.log.Info("mqtt connected", "id", cfg.ID, "broker", cfg.BrokerURL)
	}
	opts.OnConnectionLost = func(_ mqtt.Client, err error) {
		g.setStatus("reconnecting", err.Error())
		g.log.Warn("mqtt connection lost", "id", cfg.ID, "err", err)
	}
	opts.OnReconnecting = func(_ mqtt.Client, _ *mqtt.ClientOptions) { g.setStatus("reconnecting", g.lastErr) }
	g.client = mqtt.NewClient(opts)
	client := g.client
	g.mu.Unlock()

	go func() {
		tok := client.Connect()
		tok.Wait()
		if err := tok.Error(); err != nil {
			g.setStatus("error", err.Error())
			g.log.Error("mqtt connect failed", "id", cfg.ID, "err", err)
		}
	}()
}

func (g *Gateway) setStatus(s, e string) {
	g.mu.Lock()
	g.status, g.lastErr = s, e
	g.mu.Unlock()
}

// Status returns connection status and last error.
func (g *Gateway) Status() (string, string, string) {
	g.mu.RLock()
	defer g.mu.RUnlock()
	return g.status, g.lastErr, g.cfg.BrokerURL
}

func (g *Gateway) Close() {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.client != nil {
		g.client.Disconnect(500)
		g.client = nil
	}
	g.status = "disconnected"
}

// Connected reports whether the MQTT connection is up.
func (g *Gateway) Connected() bool {
	g.mu.RLock()
	defer g.mu.RUnlock()
	return g.client != nil && g.client.IsConnectionOpen()
}

func (g *Gateway) onMessage(_ mqtt.Client, m mqtt.Message) {
	kind, sn, suffix, ok := ParseTopic(m.Topic())
	if !ok {
		return
	}
	var msg Message
	if err := json.Unmarshal(m.Payload(), &msg); err != nil {
		g.log.Warn("bad payload", "topic", m.Topic(), "err", err)
		return
	}
	if strings.HasSuffix(suffix, "_reply") && msg.TID != "" {
		if ch, ok := g.pending.LoadAndDelete(msg.TID); ok {
			ch.(chan *Message) <- &msg
			return
		}
	}
	g.mu.RLock()
	id := g.cfg.ID
	g.mu.RUnlock()
	g.handler.HandleMessage(id, kind, sn, suffix, &msg, m.Payload())
}

var ErrNotConnected = errors.New("MQTT 未连接")

// Publish sends a message without waiting for a reply.
func (g *Gateway) Publish(topic string, msg *Message) error {
	g.mu.RLock()
	c := g.client
	g.mu.RUnlock()
	if c == nil || !c.IsConnectionOpen() {
		return ErrNotConnected
	}
	b, err := json.Marshal(msg)
	if err != nil {
		return err
	}
	tok := c.Publish(topic, 1, false, b)
	if !tok.WaitTimeout(10 * time.Second) {
		return errors.New("publish timeout")
	}
	return tok.Error()
}

// CallService publishes to thing/product/{gw}/services and waits for services_reply.
func (g *Gateway) CallService(ctx context.Context, gatewaySN, method string, data any, timeout time.Duration) (*ServiceReply, error) {
	return g.call(ctx, ThingTopic(gatewaySN, TopicServices), gatewaySN, method, data, timeout)
}

// SetProperty publishes to thing/product/{gw}/property/set and waits for the reply.
func (g *Gateway) SetProperty(ctx context.Context, gatewaySN string, data any, timeout time.Duration) (*ServiceReply, error) {
	return g.call(ctx, ThingTopic(gatewaySN, TopicProperty), gatewaySN, "", data, timeout)
}

func (g *Gateway) call(ctx context.Context, topic, gatewaySN, method string, data any, timeout time.Duration) (*ServiceReply, error) {
	msg, err := NewMessage(gatewaySN, method, data)
	if err != nil {
		return nil, err
	}
	ch := make(chan *Message, 1)
	g.pending.Store(msg.TID, ch)
	defer g.pending.Delete(msg.TID)
	if err := g.Publish(topic, msg); err != nil {
		return nil, err
	}
	if timeout <= 0 {
		timeout = 30 * time.Second
	}
	t := time.NewTimer(timeout)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-t.C:
		return nil, fmt.Errorf("等待设备应答超时 (%s, %s)", method, timeout)
	case r := <-ch:
		var rep ServiceReply
		if len(r.Data) > 0 {
			if err := json.Unmarshal(r.Data, &rep); err != nil {
				// property set_reply returns a per-property map; surface raw.
				rep.Output = r.Data
			}
		}
		return &rep, nil
	}
}
