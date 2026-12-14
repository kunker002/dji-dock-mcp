// Package settings holds the runtime configuration that is editable from the admin console.
package settings

import (
	"sync"

	"github.com/kunker002/dji-dock-mcp/internal/store"
)

// Platform: identity of this cloud platform as seen by DJI devices.
type Platform struct {
	AppID            string `json:"app_id"`
	AppKey           string `json:"app_key"`
	AppLicense       string `json:"app_license"`
	NTPServerHost    string `json:"ntp_server_host"`
	WorkspaceID      string `json:"workspace_id"`
	OrganizationName string `json:"organization_name"`
	// DeviceBindingCode, when non-empty, must match the code entered in DJI Pilot 2 / dock setup.
	DeviceBindingCode string `json:"device_binding_code"`
	// AutoBind accepts any dock that asks to join the organization.
	AutoBind bool `json:"auto_bind"`
	// StrictOrganization requires the organization ID entered on the dock to equal WorkspaceID.
	StrictOrganization bool `json:"strict_organization"`
	// PublicBaseURL is the externally reachable URL of this service (used for wayline download links).
	PublicBaseURL string `json:"public_base_url"`
}

// MQTTBroker is one MQTT broker the platform connects to. Several brokers can be connected at the same time,
// e.g. one per site; commands are routed to the broker the dock is attached to.
type MQTTBroker struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Enabled   bool   `json:"enabled"`
	BrokerURL string `json:"broker_url"` // tcp://host:1883, ssl://host:8883, ws://host:8083/mqtt
	Username  string `json:"username"`
	Password  string `json:"password"`
	ClientID  string `json:"client_id"`
}

// MQTT: connections used by the platform to talk with devices.
type MQTT struct {
	Brokers []MQTTBroker `json:"brokers"`

	// Legacy single-broker fields (migrated into Brokers on load).
	BrokerURL string `json:"broker_url,omitempty"`
	Username  string `json:"username,omitempty"`
	Password  string `json:"password,omitempty"`
	ClientID  string `json:"client_id,omitempty"`

	// Legacy embedded-broker device account (migrated into the MQTT user table).
	DeviceUsername string `json:"device_username,omitempty"`
	DevicePassword string `json:"device_password,omitempty"`
	// ServiceTimeoutSec bounds how long we wait for a services_reply.
	ServiceTimeoutSec int `json:"service_timeout_sec"`
}

// Live: live streaming push / play address templates.
//
// Templates support the placeholders {sn} (aircraft/dock SN), {camera} (camera/payload index such as 39-0-7),
// {video} (video index such as normal-0), {stream} (= {sn}_{camera} with unsafe characters replaced) and
// {gateway} (gateway / dock SN).
type Live struct {
	URLType      int    `json:"url_type"` // 0 Agora, 1 RTMP, 3 GB28181, 4 WHIP(WebRTC)
	PushTemplate string `json:"push_template"`
	PlayFLV      string `json:"play_flv"`
	PlayHLS      string `json:"play_hls"`
	PlayWebRTC   string `json:"play_webrtc"`
	PlayRTMP     string `json:"play_rtmp"`
	VideoQuality int    `json:"video_quality"` // 0 auto,1 smooth,2 SD,3 HD,4 UHD
	// GB28181 parameters, used when URLType == 3.
	GBServerIP   string `json:"gb_server_ip"`
	GBServerPort string `json:"gb_server_port"`
	GBServerID   string `json:"gb_server_id"`
	GBAgentID    string `json:"gb_agent_id"`
	GBAgentPwd   string `json:"gb_agent_password"`
	GBLocalPort  string `json:"gb_local_port"`
	GBChannel    string `json:"gb_channel"`
}

// OSS: object storage that docks upload media into.
type OSS struct {
	Provider string `json:"provider"` // ali | aws | minio
	Endpoint string `json:"endpoint"` // e.g. https://oss-cn-hangzhou.aliyuncs.com or http://minio:9000
	// STSEndpoint optionally overrides the endpoint used for AssumeRole.
	STSEndpoint     string `json:"sts_endpoint"`
	Bucket          string `json:"bucket"`
	Region          string `json:"region"`
	AccessKey       string `json:"access_key"`
	SecretKey       string `json:"secret_key"`
	RoleArn         string `json:"role_arn"`
	RoleSessionName string `json:"role_session_name"`
	// CredentialMode: "sts" (AssumeRole, recommended) or "static" (hand the long-term key to devices).
	CredentialMode  string `json:"credential_mode"`
	ExpireSec       int    `json:"expire_sec"`
	ObjectKeyPrefix string `json:"object_key_prefix"`
	// PublicURL is the prefix used to build browser-accessible links to uploaded media.
	PublicURL string `json:"public_url"`
}

// MCP: options of the MCP endpoint.
type MCP struct {
	Enabled bool `json:"enabled"`
	// RequireKey enforces an API key (Authorization: Bearer <key>) on /mcp.
	RequireKey bool `json:"require_key"`
	// AllowControl allows tools that move hardware (dock control, flight tasks, return home...).
	AllowControl bool `json:"allow_control"`
	// AllowRawCommand allows the generic send_service_command tool.
	AllowRawCommand bool `json:"allow_raw_command"`
}

// Map: Amap (高德) web service, used for place search and geocoding.
type Map struct {
	AmapKey string `json:"amap_key"` // Web 服务 Key
	// AmapSecret is the optional digital signature secret (数字签名私钥).
	AmapSecret  string `json:"amap_secret"`
	DefaultCity string `json:"default_city"`
}

type All struct {
	Platform Platform `json:"platform"`
	MQTT     MQTT     `json:"mqtt"`
	Live     Live     `json:"live"`
	OSS      OSS      `json:"oss"`
	MCP      MCP      `json:"mcp"`
	Map      Map      `json:"map"`
}

func Defaults() All {
	return All{
		Platform: Platform{
			NTPServerHost:    "ntp.aliyun.com",
			WorkspaceID:      "e3dea0f5-37f2-4d79-ae58-490af3228069",
			OrganizationName: "Default Organization",
			AutoBind:         true,
			PublicBaseURL:    "http://127.0.0.1:8080",
		},
		MQTT: MQTT{
			Brokers: []MQTTBroker{{
				ID: "default", Name: "默认 Broker", Enabled: true,
				BrokerURL: "tcp://127.0.0.1:1883", ClientID: "dji-dock-mcp",
			}},
			ServiceTimeoutSec: 30,
		},
		Live: Live{
			URLType:      1,
			PushTemplate: "rtmp://127.0.0.1:1935/live/{stream}",
			PlayFLV:      "http://127.0.0.1:8088/live/{stream}.flv",
			PlayHLS:      "http://127.0.0.1:8088/live/{stream}.m3u8",
			PlayWebRTC:   "webrtc://127.0.0.1/live/{stream}",
			PlayRTMP:     "rtmp://127.0.0.1:1935/live/{stream}",
			VideoQuality: 0,
		},
		OSS: OSS{
			Provider:        "minio",
			Endpoint:        "http://127.0.0.1:9000",
			Bucket:          "cloud-bucket",
			Region:          "us-east-1",
			CredentialMode:  "sts",
			ExpireSec:       3600,
			RoleSessionName: "dji-dock",
			ObjectKeyPrefix: "media",
		},
		MCP: MCP{Enabled: true, RequireKey: true, AllowControl: true, AllowRawCommand: false},
	}
}

const key = "settings"

// Manager caches settings and notifies listeners on change.
type Manager struct {
	st        *store.Store
	mu        sync.RWMutex
	cur       All
	listeners []func(old, new All)
}

func NewManager(st *store.Store) (*Manager, error) {
	m := &Manager{st: st, cur: Defaults()}
	found, err := st.GetSetting(key, &m.cur)
	if err != nil {
		return nil, err
	}
	migrated := migrate(&m.cur)
	if !found || migrated {
		if err := st.PutSetting(key, m.cur); err != nil {
			return nil, err
		}
	}
	return m, nil
}

func (m *Manager) Get() All {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.cur
}

func (m *Manager) OnChange(fn func(old, new All)) {
	m.mu.Lock()
	m.listeners = append(m.listeners, fn)
	m.mu.Unlock()
}

// Update applies fn to a copy of the current settings, persists and broadcasts it.
func (m *Manager) Update(fn func(a *All)) (All, error) {
	return m.UpdateE(func(a *All) error { fn(a); return nil })
}

// UpdateE is like Update but aborts without saving when fn returns an error.
func (m *Manager) UpdateE(fn func(a *All) error) (All, error) {
	m.mu.Lock()
	old := m.cur
	next := m.cur
	if err := fn(&next); err != nil {
		m.mu.Unlock()
		return old, err
	}
	if err := m.st.PutSetting(key, next); err != nil {
		m.mu.Unlock()
		return old, err
	}
	m.cur = next
	ls := append([]func(old, new All){}, m.listeners...)
	m.mu.Unlock()
	for _, l := range ls {
		l(old, next)
	}
	return next, nil
}

// migrate upgrades settings saved by older versions. Returns true when something changed.
func migrate(a *All) bool {
	changed := false
	if a.MQTT.BrokerURL != "" {
		if len(a.MQTT.Brokers) == 0 {
			a.MQTT.Brokers = []MQTTBroker{{
				ID: "default", Name: "默认 Broker", Enabled: true, BrokerURL: a.MQTT.BrokerURL,
				Username: a.MQTT.Username, Password: a.MQTT.Password, ClientID: a.MQTT.ClientID,
			}}
		}
		a.MQTT.BrokerURL, a.MQTT.Username, a.MQTT.Password, a.MQTT.ClientID = "", "", "", ""
		changed = true
	}
	return changed
}
