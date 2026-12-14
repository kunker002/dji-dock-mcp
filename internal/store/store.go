// Package store persists platform data in SQLite (pure Go driver, no CGO).
package store

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	_ "modernc.org/sqlite"
)

var ErrNotFound = errors.New("not found")

type Store struct {
	db *sql.DB
}

const schema = `
CREATE TABLE IF NOT EXISTS settings (
	key TEXT PRIMARY KEY,
	value TEXT NOT NULL,
	updated_at INTEGER NOT NULL
);
CREATE TABLE IF NOT EXISTS devices (
	sn TEXT PRIMARY KEY,
	gateway_sn TEXT NOT NULL DEFAULT '',
	domain INTEGER NOT NULL DEFAULT 0,
	type INTEGER NOT NULL DEFAULT 0,
	sub_type INTEGER NOT NULL DEFAULT 0,
	model TEXT NOT NULL DEFAULT '',
	callsign TEXT NOT NULL DEFAULT '',
	nickname TEXT NOT NULL DEFAULT '',
	workspace_id TEXT NOT NULL DEFAULT '',
	bound INTEGER NOT NULL DEFAULT 0,
	online INTEGER NOT NULL DEFAULT 0,
	thing_version TEXT NOT NULL DEFAULT '',
	firmware_version TEXT NOT NULL DEFAULT '',
	created_at INTEGER NOT NULL,
	updated_at INTEGER NOT NULL,
	last_seen_at INTEGER NOT NULL DEFAULT 0
);
CREATE TABLE IF NOT EXISTS waylines (
	id TEXT PRIMARY KEY,
	name TEXT NOT NULL,
	file_name TEXT NOT NULL,
	fingerprint TEXT NOT NULL,
	size INTEGER NOT NULL,
	drone_model TEXT NOT NULL DEFAULT '',
	remark TEXT NOT NULL DEFAULT '',
	created_at INTEGER NOT NULL
);
CREATE TABLE IF NOT EXISTS flight_tasks (
	flight_id TEXT PRIMARY KEY,
	name TEXT NOT NULL DEFAULT '',
	dock_sn TEXT NOT NULL,
	wayline_id TEXT NOT NULL,
	task_type INTEGER NOT NULL DEFAULT 0,
	execute_time INTEGER NOT NULL DEFAULT 0,
	rth_altitude INTEGER NOT NULL DEFAULT 100,
	out_of_control_action INTEGER NOT NULL DEFAULT 0,
	status TEXT NOT NULL DEFAULT 'created',
	progress INTEGER NOT NULL DEFAULT 0,
	current_step INTEGER NOT NULL DEFAULT 0,
	message TEXT NOT NULL DEFAULT '',
	created_at INTEGER NOT NULL,
	updated_at INTEGER NOT NULL
);
CREATE TABLE IF NOT EXISTS media_files (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	object_key TEXT NOT NULL UNIQUE,
	name TEXT NOT NULL,
	path TEXT NOT NULL DEFAULT '',
	gateway_sn TEXT NOT NULL DEFAULT '',
	flight_id TEXT NOT NULL DEFAULT '',
	drone_model_key TEXT NOT NULL DEFAULT '',
	payload_model_key TEXT NOT NULL DEFAULT '',
	is_original INTEGER NOT NULL DEFAULT 1,
	metadata TEXT NOT NULL DEFAULT '{}',
	created_at INTEGER NOT NULL
);
CREATE TABLE IF NOT EXISTS hms_alerts (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	gateway_sn TEXT NOT NULL,
	device_type TEXT NOT NULL DEFAULT '',
	level INTEGER NOT NULL DEFAULT 0,
	module INTEGER NOT NULL DEFAULT 0,
	code TEXT NOT NULL,
	in_the_sky INTEGER NOT NULL DEFAULT 0,
	args TEXT NOT NULL DEFAULT '{}',
	created_at INTEGER NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_hms_gw ON hms_alerts(gateway_sn, created_at);
CREATE TABLE IF NOT EXISTS mcp_keys (
	id TEXT PRIMARY KEY,
	name TEXT NOT NULL,
	key_hash TEXT NOT NULL UNIQUE,
	key_prefix TEXT NOT NULL,
	enabled INTEGER NOT NULL DEFAULT 1,
	created_at INTEGER NOT NULL,
	last_used_at INTEGER NOT NULL DEFAULT 0
);
CREATE TABLE IF NOT EXISTS mqtt_users (
	id TEXT PRIMARY KEY,
	username TEXT NOT NULL UNIQUE,
	salt TEXT NOT NULL,
	password_hash TEXT NOT NULL,
	role TEXT NOT NULL DEFAULT 'device',
	allowed_sns TEXT NOT NULL DEFAULT '',
	enabled INTEGER NOT NULL DEFAULT 1,
	remark TEXT NOT NULL DEFAULT '',
	created_at INTEGER NOT NULL,
	updated_at INTEGER NOT NULL,
	last_login_at INTEGER NOT NULL DEFAULT 0
);
CREATE TABLE IF NOT EXISTS audit_logs (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	source TEXT NOT NULL,
	actor TEXT NOT NULL DEFAULT '',
	gateway_sn TEXT NOT NULL DEFAULT '',
	method TEXT NOT NULL,
	request TEXT NOT NULL DEFAULT '',
	result TEXT NOT NULL DEFAULT '',
	created_at INTEGER NOT NULL
);
`

func Open(dataDir string) (*Store, error) {
	if err := os.MkdirAll(dataDir, 0o755); err != nil {
		return nil, err
	}
	dsn := "file:" + filepath.Join(dataDir, "dji-dock-mcp.db") + "?_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)&_pragma=foreign_keys(1)"
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	if _, err := db.Exec(schema); err != nil {
		return nil, fmt.Errorf("migrate: %w", err)
	}
	// Additive column migrations for databases created by older versions.
	for _, stmt := range []string{
		`ALTER TABLE devices ADD COLUMN broker_id TEXT NOT NULL DEFAULT ''`,
	} {
		if _, err := db.Exec(stmt); err != nil && !strings.Contains(err.Error(), "duplicate column") {
			return nil, fmt.Errorf("migrate: %w", err)
		}
	}
	return &Store{db: db}, nil
}

func (s *Store) Close() error { return s.db.Close() }

func now() int64 { return time.Now().UnixMilli() }

func b2i(b bool) int {
	if b {
		return 1
	}
	return 0
}

// ---------- settings ----------

func (s *Store) GetSetting(key string, out any) (bool, error) {
	var v string
	err := s.db.QueryRow(`SELECT value FROM settings WHERE key=?`, key).Scan(&v)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return true, json.Unmarshal([]byte(v), out)
}

func (s *Store) PutSetting(key string, val any) error {
	b, err := json.Marshal(val)
	if err != nil {
		return err
	}
	_, err = s.db.Exec(`INSERT INTO settings(key,value,updated_at) VALUES(?,?,?)
		ON CONFLICT(key) DO UPDATE SET value=excluded.value, updated_at=excluded.updated_at`, key, string(b), now())
	return err
}

// ---------- devices ----------

type Device struct {
	SN              string `json:"sn"`
	GatewaySN       string `json:"gateway_sn"`
	Domain          int    `json:"domain"`
	Type            int    `json:"type"`
	SubType         int    `json:"sub_type"`
	Model           string `json:"model"`
	Callsign        string `json:"callsign"`
	Nickname        string `json:"nickname"`
	WorkspaceID     string `json:"workspace_id"`
	Bound           bool   `json:"bound"`
	Online          bool   `json:"online"`
	ThingVersion    string `json:"thing_version"`
	FirmwareVersion string `json:"firmware_version"`
	CreatedAt       int64  `json:"created_at"`
	UpdatedAt       int64  `json:"updated_at"`
	LastSeenAt      int64  `json:"last_seen_at"`
	BrokerID        string `json:"broker_id"`
}

const deviceCols = `sn,gateway_sn,domain,type,sub_type,model,callsign,nickname,workspace_id,bound,online,thing_version,firmware_version,created_at,updated_at,last_seen_at,broker_id`

func scanDevice(sc interface{ Scan(...any) error }) (*Device, error) {
	var d Device
	var bound, online int
	err := sc.Scan(&d.SN, &d.GatewaySN, &d.Domain, &d.Type, &d.SubType, &d.Model, &d.Callsign, &d.Nickname, &d.WorkspaceID,
		&bound, &online, &d.ThingVersion, &d.FirmwareVersion, &d.CreatedAt, &d.UpdatedAt, &d.LastSeenAt, &d.BrokerID)
	if err != nil {
		return nil, err
	}
	d.Bound, d.Online = bound == 1, online == 1
	return &d, nil
}

// UpsertDeviceTopo inserts or updates a device reported via update_topo.
func (s *Store) UpsertDeviceTopo(d *Device) error {
	t := now()
	_, err := s.db.Exec(`INSERT INTO devices(sn,gateway_sn,domain,type,sub_type,model,thing_version,online,created_at,updated_at,last_seen_at,broker_id)
		VALUES(?,?,?,?,?,?,?,?,?,?,?,?)
		ON CONFLICT(sn) DO UPDATE SET gateway_sn=excluded.gateway_sn, domain=excluded.domain, type=excluded.type,
		sub_type=excluded.sub_type, model=excluded.model, thing_version=excluded.thing_version, online=excluded.online,
		updated_at=excluded.updated_at, last_seen_at=excluded.last_seen_at, broker_id=excluded.broker_id`,
		d.SN, d.GatewaySN, d.Domain, d.Type, d.SubType, d.Model, d.ThingVersion, b2i(d.Online), t, t, t, d.BrokerID)
	return err
}

func (s *Store) SetDeviceOnline(sn string, online bool) error {
	_, err := s.db.Exec(`UPDATE devices SET online=?, updated_at=? WHERE sn=?`, b2i(online), now(), sn)
	return err
}

func (s *Store) SetSubDevicesOffline(gatewaySN string, keep []string) error {
	q := `UPDATE devices SET online=0, updated_at=? WHERE gateway_sn=? AND sn<>gateway_sn`
	args := []any{now(), gatewaySN}
	for _, k := range keep {
		q += ` AND sn<>?`
		args = append(args, k)
	}
	_, err := s.db.Exec(q, args...)
	return err
}

func (s *Store) TouchDevice(sn string) error {
	_, err := s.db.Exec(`UPDATE devices SET last_seen_at=? WHERE sn=?`, now(), sn)
	return err
}

func (s *Store) BindDevice(sn, workspaceID, callsign string) error {
	t := now()
	_, err := s.db.Exec(`INSERT INTO devices(sn,workspace_id,callsign,bound,created_at,updated_at) VALUES(?,?,?,1,?,?)
		ON CONFLICT(sn) DO UPDATE SET workspace_id=excluded.workspace_id, callsign=excluded.callsign, bound=1, updated_at=excluded.updated_at`,
		sn, workspaceID, callsign, t, t)
	return err
}

func (s *Store) UpdateDeviceMeta(sn, nickname string, bound *bool) error {
	if bound != nil {
		_, err := s.db.Exec(`UPDATE devices SET nickname=?, bound=?, updated_at=? WHERE sn=?`, nickname, b2i(*bound), now(), sn)
		return err
	}
	_, err := s.db.Exec(`UPDATE devices SET nickname=?, updated_at=? WHERE sn=?`, nickname, now(), sn)
	return err
}

// SetDeviceBroker remembers which MQTT broker a gateway is attached to.
func (s *Store) SetDeviceBroker(sn, brokerID string) error {
	_, err := s.db.Exec(`UPDATE devices SET broker_id=? WHERE sn=? AND broker_id<>?`, brokerID, sn, brokerID)
	return err
}

// FindDevice looks a device up by SN, alias (nickname) or callsign (case-insensitive).
func (s *Store) FindDevice(ref string) (*Device, error) {
	if d, err := s.GetDevice(ref); err == nil {
		return d, nil
	}
	ref = strings.TrimSpace(ref)
	if ref == "" {
		return nil, ErrNotFound
	}
	d, err := scanDevice(s.db.QueryRow(`SELECT `+deviceCols+` FROM devices WHERE lower(nickname)=lower(?) OR lower(callsign)=lower(?)
		ORDER BY (lower(nickname)=lower(?)) DESC, domain DESC LIMIT 1`, ref, ref, ref))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	return d, err
}

// AliasTaken reports whether another device already uses alias.
func (s *Store) AliasTaken(sn, alias string) bool {
	var n int
	_ = s.db.QueryRow(`SELECT count(*) FROM devices WHERE sn<>? AND (lower(nickname)=lower(?) OR sn=?)`, sn, alias, alias).Scan(&n)
	return n > 0
}

func (s *Store) SetFirmwareVersion(sn, v string) error {
	_, err := s.db.Exec(`UPDATE devices SET firmware_version=? WHERE sn=? AND firmware_version<>?`, v, sn, v)
	return err
}

func (s *Store) DeleteDevice(sn string) error {
	_, err := s.db.Exec(`DELETE FROM devices WHERE sn=?`, sn)
	return err
}

func (s *Store) GetDevice(sn string) (*Device, error) {
	d, err := scanDevice(s.db.QueryRow(`SELECT `+deviceCols+` FROM devices WHERE sn=?`, sn))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	return d, err
}

func (s *Store) ListDevices() ([]*Device, error) {
	rows, err := s.db.Query(`SELECT ` + deviceCols + ` FROM devices ORDER BY domain DESC, sn`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []*Device{}
	for rows.Next() {
		d, err := scanDevice(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	return out, rows.Err()
}

// ---------- waylines ----------

type Wayline struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	FileName    string `json:"file_name"`
	Fingerprint string `json:"fingerprint"`
	Size        int64  `json:"size"`
	DroneModel  string `json:"drone_model"`
	Remark      string `json:"remark"`
	CreatedAt   int64  `json:"created_at"`
}

func (s *Store) CreateWayline(w *Wayline) error {
	w.CreatedAt = now()
	_, err := s.db.Exec(`INSERT INTO waylines(id,name,file_name,fingerprint,size,drone_model,remark,created_at) VALUES(?,?,?,?,?,?,?,?)`,
		w.ID, w.Name, w.FileName, w.Fingerprint, w.Size, w.DroneModel, w.Remark, w.CreatedAt)
	return err
}

func (s *Store) GetWayline(id string) (*Wayline, error) {
	var w Wayline
	err := s.db.QueryRow(`SELECT id,name,file_name,fingerprint,size,drone_model,remark,created_at FROM waylines WHERE id=?`, id).
		Scan(&w.ID, &w.Name, &w.FileName, &w.Fingerprint, &w.Size, &w.DroneModel, &w.Remark, &w.CreatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	return &w, err
}

func (s *Store) ListWaylines() ([]*Wayline, error) {
	rows, err := s.db.Query(`SELECT id,name,file_name,fingerprint,size,drone_model,remark,created_at FROM waylines ORDER BY created_at DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []*Wayline{}
	for rows.Next() {
		var w Wayline
		if err := rows.Scan(&w.ID, &w.Name, &w.FileName, &w.Fingerprint, &w.Size, &w.DroneModel, &w.Remark, &w.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, &w)
	}
	return out, rows.Err()
}

func (s *Store) DeleteWayline(id string) error {
	_, err := s.db.Exec(`DELETE FROM waylines WHERE id=?`, id)
	return err
}

// ---------- flight tasks ----------

type FlightTask struct {
	FlightID           string `json:"flight_id"`
	Name               string `json:"name"`
	DockSN             string `json:"dock_sn"`
	WaylineID          string `json:"wayline_id"`
	TaskType           int    `json:"task_type"`
	ExecuteTime        int64  `json:"execute_time"`
	RthAltitude        int    `json:"rth_altitude"`
	OutOfControlAction int    `json:"out_of_control_action"`
	Status             string `json:"status"`
	Progress           int    `json:"progress"`
	CurrentStep        int    `json:"current_step"`
	Message            string `json:"message"`
	CreatedAt          int64  `json:"created_at"`
	UpdatedAt          int64  `json:"updated_at"`
}

const taskCols = `flight_id,name,dock_sn,wayline_id,task_type,execute_time,rth_altitude,out_of_control_action,status,progress,current_step,message,created_at,updated_at`

func scanTask(sc interface{ Scan(...any) error }) (*FlightTask, error) {
	var t FlightTask
	err := sc.Scan(&t.FlightID, &t.Name, &t.DockSN, &t.WaylineID, &t.TaskType, &t.ExecuteTime, &t.RthAltitude, &t.OutOfControlAction,
		&t.Status, &t.Progress, &t.CurrentStep, &t.Message, &t.CreatedAt, &t.UpdatedAt)
	return &t, err
}

func (s *Store) CreateFlightTask(t *FlightTask) error {
	t.CreatedAt, t.UpdatedAt = now(), now()
	_, err := s.db.Exec(`INSERT INTO flight_tasks(`+taskCols+`) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		t.FlightID, t.Name, t.DockSN, t.WaylineID, t.TaskType, t.ExecuteTime, t.RthAltitude, t.OutOfControlAction,
		t.Status, t.Progress, t.CurrentStep, t.Message, t.CreatedAt, t.UpdatedAt)
	return err
}

func (s *Store) UpdateFlightTaskStatus(flightID, status, message string, progress, step int) error {
	_, err := s.db.Exec(`UPDATE flight_tasks SET status=?, message=?, progress=?, current_step=?, updated_at=? WHERE flight_id=?`,
		status, message, progress, step, now(), flightID)
	return err
}

func (s *Store) GetFlightTask(id string) (*FlightTask, error) {
	t, err := scanTask(s.db.QueryRow(`SELECT `+taskCols+` FROM flight_tasks WHERE flight_id=?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	return t, err
}

func (s *Store) ListFlightTasks(dockSN string, limit int) ([]*FlightTask, error) {
	if limit <= 0 || limit > 500 {
		limit = 100
	}
	q := `SELECT ` + taskCols + ` FROM flight_tasks`
	args := []any{}
	if dockSN != "" {
		q += ` WHERE dock_sn=?`
		args = append(args, dockSN)
	}
	q += ` ORDER BY created_at DESC LIMIT ?`
	args = append(args, limit)
	rows, err := s.db.Query(q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []*FlightTask{}
	for rows.Next() {
		t, err := scanTask(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

func (s *Store) PendingTimedTasks() ([]*FlightTask, error) {
	rows, err := s.db.Query(`SELECT ` + taskCols + ` FROM flight_tasks WHERE status='prepared' AND task_type=1`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []*FlightTask{}
	for rows.Next() {
		t, err := scanTask(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

// ---------- media ----------

type MediaFile struct {
	ID              int64           `json:"id"`
	ObjectKey       string          `json:"object_key"`
	Name            string          `json:"name"`
	Path            string          `json:"path"`
	GatewaySN       string          `json:"gateway_sn"`
	FlightID        string          `json:"flight_id"`
	DroneModelKey   string          `json:"drone_model_key"`
	PayloadModelKey string          `json:"payload_model_key"`
	IsOriginal      bool            `json:"is_original"`
	Metadata        json.RawMessage `json:"metadata"`
	CreatedAt       int64           `json:"created_at"`
	URL             string          `json:"url,omitempty"`
}

func (s *Store) InsertMedia(m *MediaFile) error {
	if len(m.Metadata) == 0 {
		m.Metadata = json.RawMessage("{}")
	}
	_, err := s.db.Exec(`INSERT INTO media_files(object_key,name,path,gateway_sn,flight_id,drone_model_key,payload_model_key,is_original,metadata,created_at)
		VALUES(?,?,?,?,?,?,?,?,?,?) ON CONFLICT(object_key) DO NOTHING`,
		m.ObjectKey, m.Name, m.Path, m.GatewaySN, m.FlightID, m.DroneModelKey, m.PayloadModelKey, b2i(m.IsOriginal), string(m.Metadata), now())
	return err
}

func (s *Store) ListMedia(gatewaySN, flightID string, limit int) ([]*MediaFile, error) {
	if limit <= 0 || limit > 1000 {
		limit = 100
	}
	q := `SELECT id,object_key,name,path,gateway_sn,flight_id,drone_model_key,payload_model_key,is_original,metadata,created_at FROM media_files WHERE 1=1`
	args := []any{}
	if gatewaySN != "" {
		q += ` AND gateway_sn=?`
		args = append(args, gatewaySN)
	}
	if flightID != "" {
		q += ` AND flight_id=?`
		args = append(args, flightID)
	}
	q += ` ORDER BY id DESC LIMIT ?`
	args = append(args, limit)
	rows, err := s.db.Query(q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []*MediaFile{}
	for rows.Next() {
		var m MediaFile
		var orig int
		var meta string
		if err := rows.Scan(&m.ID, &m.ObjectKey, &m.Name, &m.Path, &m.GatewaySN, &m.FlightID, &m.DroneModelKey, &m.PayloadModelKey, &orig, &meta, &m.CreatedAt); err != nil {
			return nil, err
		}
		m.IsOriginal = orig == 1
		m.Metadata = json.RawMessage(meta)
		out = append(out, &m)
	}
	return out, rows.Err()
}

// ---------- HMS ----------

type HMSAlert struct {
	ID         int64           `json:"id"`
	GatewaySN  string          `json:"gateway_sn"`
	DeviceType string          `json:"device_type"`
	Level      int             `json:"level"`
	Module     int             `json:"module"`
	Code       string          `json:"code"`
	InTheSky   bool            `json:"in_the_sky"`
	Args       json.RawMessage `json:"args"`
	CreatedAt  int64           `json:"created_at"`
}

func (s *Store) InsertHMS(a *HMSAlert) error {
	if len(a.Args) == 0 {
		a.Args = json.RawMessage("{}")
	}
	_, err := s.db.Exec(`INSERT INTO hms_alerts(gateway_sn,device_type,level,module,code,in_the_sky,args,created_at) VALUES(?,?,?,?,?,?,?,?)`,
		a.GatewaySN, a.DeviceType, a.Level, a.Module, a.Code, b2i(a.InTheSky), string(a.Args), now())
	return err
}

func (s *Store) ListHMS(gatewaySN string, minLevel, limit int) ([]*HMSAlert, error) {
	if limit <= 0 || limit > 1000 {
		limit = 100
	}
	q := `SELECT id,gateway_sn,device_type,level,module,code,in_the_sky,args,created_at FROM hms_alerts WHERE level>=?`
	args := []any{minLevel}
	if gatewaySN != "" {
		q += ` AND gateway_sn=?`
		args = append(args, gatewaySN)
	}
	q += ` ORDER BY id DESC LIMIT ?`
	args = append(args, limit)
	rows, err := s.db.Query(q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []*HMSAlert{}
	for rows.Next() {
		var a HMSAlert
		var sky int
		var ar string
		if err := rows.Scan(&a.ID, &a.GatewaySN, &a.DeviceType, &a.Level, &a.Module, &a.Code, &sky, &ar, &a.CreatedAt); err != nil {
			return nil, err
		}
		a.InTheSky = sky == 1
		a.Args = json.RawMessage(ar)
		out = append(out, &a)
	}
	return out, rows.Err()
}

// ---------- MCP keys ----------

type MCPKey struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	KeyPrefix  string `json:"key_prefix"`
	Enabled    bool   `json:"enabled"`
	CreatedAt  int64  `json:"created_at"`
	LastUsedAt int64  `json:"last_used_at"`
}

func (s *Store) CreateMCPKey(k *MCPKey, hash string) error {
	k.CreatedAt = now()
	_, err := s.db.Exec(`INSERT INTO mcp_keys(id,name,key_hash,key_prefix,enabled,created_at) VALUES(?,?,?,?,?,?)`,
		k.ID, k.Name, hash, k.KeyPrefix, b2i(k.Enabled), k.CreatedAt)
	return err
}

func (s *Store) ListMCPKeys() ([]*MCPKey, error) {
	rows, err := s.db.Query(`SELECT id,name,key_prefix,enabled,created_at,last_used_at FROM mcp_keys ORDER BY created_at DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []*MCPKey{}
	for rows.Next() {
		var k MCPKey
		var en int
		if err := rows.Scan(&k.ID, &k.Name, &k.KeyPrefix, &en, &k.CreatedAt, &k.LastUsedAt); err != nil {
			return nil, err
		}
		k.Enabled = en == 1
		out = append(out, &k)
	}
	return out, rows.Err()
}

// LookupMCPKey returns the key with the given hash if it exists and is enabled.
func (s *Store) LookupMCPKey(hash string) (*MCPKey, error) {
	var k MCPKey
	var en int
	err := s.db.QueryRow(`SELECT id,name,key_prefix,enabled,created_at,last_used_at FROM mcp_keys WHERE key_hash=?`, hash).
		Scan(&k.ID, &k.Name, &k.KeyPrefix, &en, &k.CreatedAt, &k.LastUsedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	k.Enabled = en == 1
	if !k.Enabled {
		return nil, ErrNotFound
	}
	_, _ = s.db.Exec(`UPDATE mcp_keys SET last_used_at=? WHERE id=?`, now(), k.ID)
	return &k, nil
}

func (s *Store) SetMCPKeyEnabled(id string, enabled bool) error {
	_, err := s.db.Exec(`UPDATE mcp_keys SET enabled=? WHERE id=?`, b2i(enabled), id)
	return err
}

func (s *Store) DeleteMCPKey(id string) error {
	_, err := s.db.Exec(`DELETE FROM mcp_keys WHERE id=?`, id)
	return err
}

// ---------- audit ----------

type AuditLog struct {
	ID        int64  `json:"id"`
	Source    string `json:"source"`
	Actor     string `json:"actor"`
	GatewaySN string `json:"gateway_sn"`
	Method    string `json:"method"`
	Request   string `json:"request"`
	Result    string `json:"result"`
	CreatedAt int64  `json:"created_at"`
}

func (s *Store) InsertAudit(a *AuditLog) {
	_, _ = s.db.Exec(`INSERT INTO audit_logs(source,actor,gateway_sn,method,request,result,created_at) VALUES(?,?,?,?,?,?,?)`,
		a.Source, a.Actor, a.GatewaySN, a.Method, a.Request, a.Result, now())
}

func (s *Store) ListAudit(limit int) ([]*AuditLog, error) {
	if limit <= 0 || limit > 1000 {
		limit = 200
	}
	rows, err := s.db.Query(`SELECT id,source,actor,gateway_sn,method,request,result,created_at FROM audit_logs ORDER BY id DESC LIMIT ?`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []*AuditLog{}
	for rows.Next() {
		var a AuditLog
		if err := rows.Scan(&a.ID, &a.Source, &a.Actor, &a.GatewaySN, &a.Method, &a.Request, &a.Result, &a.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, &a)
	}
	return out, rows.Err()
}

// ---------- embedded broker users ----------

// MQTTUser is an account on the embedded MQTT broker.
type MQTTUser struct {
	ID           string `json:"id"`
	Username     string `json:"username"`
	Salt         string `json:"-"`
	PasswordHash string `json:"-"`
	// Role: device (docks / RCs, optionally restricted to AllowedSNs) or platform (full access).
	Role        string `json:"role"`
	AllowedSNs  string `json:"allowed_sns"` // comma separated, empty = any
	Enabled     bool   `json:"enabled"`
	Remark      string `json:"remark"`
	CreatedAt   int64  `json:"created_at"`
	UpdatedAt   int64  `json:"updated_at"`
	LastLoginAt int64  `json:"last_login_at"`
}

const mqttUserCols = `id,username,salt,password_hash,role,allowed_sns,enabled,remark,created_at,updated_at,last_login_at`

func scanMQTTUser(sc interface{ Scan(...any) error }) (*MQTTUser, error) {
	var u MQTTUser
	var en int
	if err := sc.Scan(&u.ID, &u.Username, &u.Salt, &u.PasswordHash, &u.Role, &u.AllowedSNs, &en, &u.Remark, &u.CreatedAt, &u.UpdatedAt, &u.LastLoginAt); err != nil {
		return nil, err
	}
	u.Enabled = en == 1
	return &u, nil
}

func (s *Store) ListMQTTUsers() ([]*MQTTUser, error) {
	rows, err := s.db.Query(`SELECT ` + mqttUserCols + ` FROM mqtt_users ORDER BY created_at`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []*MQTTUser{}
	for rows.Next() {
		u, err := scanMQTTUser(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, u)
	}
	return out, rows.Err()
}

func (s *Store) GetMQTTUser(id string) (*MQTTUser, error) {
	u, err := scanMQTTUser(s.db.QueryRow(`SELECT `+mqttUserCols+` FROM mqtt_users WHERE id=?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	return u, err
}

func (s *Store) CreateMQTTUser(u *MQTTUser) error {
	u.CreatedAt, u.UpdatedAt = now(), now()
	_, err := s.db.Exec(`INSERT INTO mqtt_users(`+mqttUserCols+`) VALUES(?,?,?,?,?,?,?,?,?,?,0)`,
		u.ID, u.Username, u.Salt, u.PasswordHash, u.Role, u.AllowedSNs, b2i(u.Enabled), u.Remark, u.CreatedAt, u.UpdatedAt)
	if err != nil && strings.Contains(err.Error(), "UNIQUE") {
		return errors.New("用户名已存在")
	}
	return err
}

func (s *Store) UpdateMQTTUser(u *MQTTUser) error {
	_, err := s.db.Exec(`UPDATE mqtt_users SET salt=?, password_hash=?, role=?, allowed_sns=?, enabled=?, remark=?, updated_at=? WHERE id=?`,
		u.Salt, u.PasswordHash, u.Role, u.AllowedSNs, b2i(u.Enabled), u.Remark, now(), u.ID)
	return err
}

func (s *Store) TouchMQTTUser(id string) {
	_, _ = s.db.Exec(`UPDATE mqtt_users SET last_login_at=? WHERE id=?`, now(), id)
}

func (s *Store) DeleteMQTTUser(id string) error {
	_, err := s.db.Exec(`DELETE FROM mqtt_users WHERE id=?`, id)
	return err
}
