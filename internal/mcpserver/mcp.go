// Package mcpserver exposes the platform as an MCP (Model Context Protocol) server.
package mcpserver

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"sort"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/kunker002/dji-dock-mcp/internal/dji"
	"github.com/kunker002/dji-dock-mcp/internal/service"
)

type ctxKey struct{}

func actorFrom(ctx context.Context) service.Actor {
	if a, ok := ctx.Value(ctxKey{}).(service.Actor); ok {
		return a
	}
	return service.Actor{Source: "mcp", Name: "anonymous"}
}

// HashKey hashes an API key for storage/lookup.
func HashKey(k string) string {
	h := sha256.Sum256([]byte(k))
	return hex.EncodeToString(h[:])
}

type Server struct {
	svc     *service.Service
	server  *mcp.Server
	handler http.Handler
	version string
}

func New(svc *service.Service, version string) *Server {
	s := &Server{svc: svc, version: version}
	s.server = mcp.NewServer(&mcp.Implementation{Name: "dji-dock-mcp", Title: "DJI Dock Cloud API MCP", Version: version}, &mcp.ServerOptions{
		Instructions: "本服务对接大疆上云 API（DJI Cloud API），可查询机场/飞行器状态、开启直播并获取播放地址、" +
			"下发机场远程调试指令、创建航线飞行任务、查询媒体文件与 HMS 告警。" +
			"控制类操作会让真实设备动作，执行前请确认设备状态（如 mode_code、drone_in_dock）。",
	})
	s.register()
	s.handler = mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return s.server }, nil)
	return s
}

// Handler returns the HTTP handler for /mcp with API-key authentication.
func (s *Server) Handler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		cfg := s.svc.Settings.Get().MCP
		if !cfg.Enabled {
			http.Error(w, "MCP service disabled", http.StatusServiceUnavailable)
			return
		}
		actor := service.Actor{Source: "mcp", Name: "anonymous"}
		key := strings.TrimSpace(strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer "))
		if key == "" {
			key = r.Header.Get("X-API-Key")
		}
		if key == "" {
			key = r.URL.Query().Get("key")
		}
		if key != "" {
			k, err := s.svc.St.LookupMCPKey(HashKey(key))
			if err == nil {
				actor.Name = k.Name
			} else if cfg.RequireKey {
				w.Header().Set("WWW-Authenticate", `Bearer realm="dji-dock-mcp"`)
				http.Error(w, "invalid API key", http.StatusUnauthorized)
				return
			}
		} else if cfg.RequireKey {
			w.Header().Set("WWW-Authenticate", `Bearer realm="dji-dock-mcp"`)
			http.Error(w, "missing API key (Authorization: Bearer <key>)", http.StatusUnauthorized)
			return
		}
		s.handler.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), ctxKey{}, actor)))
	})
}

func (s *Server) requireControl() error {
	if !s.svc.Settings.Get().MCP.AllowControl {
		return service.ErrControlDisabled
	}
	return nil
}

// ---- tool inputs ----

type empty struct{}

type listDevicesIn struct {
	OnlineOnly bool `json:"online_only,omitempty" jsonschema:"仅返回在线设备"`
}

type snIn struct {
	SN string `json:"sn" jsonschema:"设备 SN 或别名（机场或飞行器）"`
}

type getDeviceIn struct {
	SN         string `json:"sn" jsonschema:"设备 SN 或别名"`
	IncludeRaw bool   `json:"include_raw,omitempty" jsonschema:"是否返回完整 OSD/state 原始数据"`
}

type startLiveIn struct {
	SN           string `json:"sn" jsonschema:"要直播的设备 SN（机场 SN 即机场相机，飞行器 SN 即飞行器相机）"`
	CameraIndex  string `json:"camera_index,omitempty" jsonschema:"相机索引，如 39-0-7（可通过 list_cameras 获取，留空自动选择第一个）"`
	VideoIndex   string `json:"video_index,omitempty" jsonschema:"码流索引，默认 normal-0"`
	VideoQuality *int   `json:"video_quality,omitempty" jsonschema:"清晰度 0自适应 1流畅 2标清 3高清 4超清"`
}

type liveRefIn struct {
	SN          string `json:"sn" jsonschema:"设备 SN，或完整 video_id (sn/camera_index/video_index)"`
	CameraIndex string `json:"camera_index,omitempty" jsonschema:"相机索引"`
	VideoIndex  string `json:"video_index,omitempty" jsonschema:"码流索引，默认 normal-0"`
}

type liveQualityIn struct {
	liveRefIn
	VideoQuality int `json:"video_quality" jsonschema:"清晰度 0自适应 1流畅 2标清 3高清 4超清"`
}

type lensIn struct {
	liveRefIn
	Lens string `json:"lens" jsonschema:"镜头类型: wide | zoom | ir"`
}

type dockControlIn struct {
	DockSN string         `json:"dock_sn" jsonschema:"机场 SN 或别名"`
	Action string         `json:"action" jsonschema:"指令，见工具描述中的列表"`
	Data   map[string]any `json:"data,omitempty" jsonschema:"可选的指令参数"`
}

type createTaskIn struct {
	DockSN               string `json:"dock_sn" jsonschema:"机场 SN 或别名"`
	WaylineID            string `json:"wayline_id" jsonschema:"航线 ID（list_waylines 获取）"`
	Name                 string `json:"name,omitempty" jsonschema:"任务名称"`
	TaskType             int    `json:"task_type,omitempty" jsonschema:"0 立即执行(默认)，1 定时执行"`
	ExecuteTime          int64  `json:"execute_time,omitempty" jsonschema:"定时任务执行时间，Unix 毫秒时间戳"`
	RthAltitude          int    `json:"rth_altitude,omitempty" jsonschema:"返航高度(米)，默认取机场安全参数"`
	OutOfControlAction   *int   `json:"out_of_control_action,omitempty" jsonschema:"失控动作 0返航 1悬停 2降落，默认取机场安全参数"`
	RthMode              *int   `json:"rth_mode,omitempty" jsonschema:"返航模式 0智能高度 1设定高度，默认取机场安全参数"`
	WaylinePrecisionType *int   `json:"wayline_precision_type,omitempty" jsonschema:"航线精度 0 GNSS 1 高精度RTK（可选）"`
}

type flightControlIn struct {
	DockSN    string   `json:"dock_sn" jsonschema:"机场 SN 或别名"`
	Action    string   `json:"action" jsonschema:"pause | recovery | undo | return_home | return_home_cancel"`
	FlightIDs []string `json:"flight_ids,omitempty" jsonschema:"undo 时要取消的任务 ID 列表"`
}

type listTasksIn struct {
	DockSN string `json:"dock_sn,omitempty" jsonschema:"按机场过滤"`
	Limit  int    `json:"limit,omitempty" jsonschema:"返回条数，默认 20"`
}

type flightIDIn struct {
	FlightID string `json:"flight_id" jsonschema:"任务 ID"`
}

type listMediaIn struct {
	GatewaySN string `json:"gateway_sn,omitempty" jsonschema:"按机场 SN 过滤"`
	FlightID  string `json:"flight_id,omitempty" jsonschema:"按任务 ID 过滤"`
	Limit     int    `json:"limit,omitempty" jsonschema:"返回条数，默认 50"`
}

type listHMSIn struct {
	GatewaySN string `json:"gateway_sn,omitempty" jsonschema:"按机场 SN 过滤"`
	MinLevel  int    `json:"min_level,omitempty" jsonschema:"最低告警等级 0通知 1提醒 2警告"`
	Limit     int    `json:"limit,omitempty" jsonschema:"返回条数，默认 50"`
}

type eventsIn struct {
	GatewaySN string `json:"gateway_sn,omitempty" jsonschema:"按网关 SN 过滤"`
	Method    string `json:"method,omitempty" jsonschema:"按事件 method 过滤，如 flighttask_progress, cover_open"`
	Limit     int    `json:"limit,omitempty" jsonschema:"返回条数，默认 30"`
}

type dockRefIn struct {
	DockSN string `json:"dock_sn" jsonschema:"机场 SN 或别名"`
}

type takeoffIn struct {
	DockSN         string  `json:"dock_sn" jsonschema:"机场 SN 或别名"`
	Place          string  `json:"place,omitempty" jsonschema:"目标地名（通过高德解析为坐标），与经纬度二选一"`
	City           string  `json:"city,omitempty" jsonschema:"地名所在城市，提高解析准确度"`
	Latitude       float64 `json:"latitude,omitempty" jsonschema:"目标纬度 WGS-84"`
	Longitude      float64 `json:"longitude,omitempty" jsonschema:"目标经度 WGS-84"`
	Height         float64 `json:"height,omitempty" jsonschema:"目标高度，相对机场（米），默认取机场的指点飞行高度"`
	AbsoluteHeight float64 `json:"absolute_height,omitempty" jsonschema:"目标椭球高（米），填写后忽略 height"`
	MaxSpeed       int     `json:"max_speed,omitempty" jsonschema:"最大速度 m/s 1~15，默认取机场安全参数"`
	Simulate       bool    `json:"simulate,omitempty" jsonschema:"模拟飞行（simulate_mission），飞行器不会真正起飞，用于调试（Dock 2/3）"`
}

type cameraIn struct {
	DockSN       string  `json:"dock_sn" jsonschema:"机场 SN 或别名"`
	Action       string  `json:"action" jsonschema:"grab 抢夺负载控制权 | gimbal_reset 云台复位 | nudge 云台微调 | aim 对准画面点 | look_at 对准经纬度 | mode 切换模式 | photo 拍照 | photo_stop 停止拍照 | recording_start 开始录像 | recording_stop 停止录像 | zoom 变焦 | split 分屏"`
	PayloadIndex string  `json:"payload_index,omitempty" jsonschema:"负载编号 {type}-{sub_type}-{gimbal_index}，如 89-0-0；不填取飞行器第一个相机"`
	GrabFirst    bool    `json:"grab_authority,omitempty" jsonschema:"执行前先抢夺负载控制权（payload_authority_grab）"`
	ResetMode    string  `json:"reset_mode,omitempty" jsonschema:"gimbal_reset：recenter 回中 | down 镜头向下 | yaw_recenter 偏航回中 | pitch_down 俯仰向下"`
	CameraType   string  `json:"camera_type,omitempty" jsonschema:"镜头：wide 广角 | zoom 变焦 | ir 红外；aim/nudge 默认 wide，zoom 默认 zoom"`
	Locked       bool    `json:"locked,omitempty" jsonschema:"aim/look_at：锁定机头与云台相对关系"`
	X            float64 `json:"x,omitempty" jsonschema:"aim：画面横坐标 0~1（0.5 为中心）"`
	Y            float64 `json:"y,omitempty" jsonschema:"aim：画面纵坐标 0~1（0.5 为中心）"`
	Direction    string  `json:"direction,omitempty" jsonschema:"nudge：up 上 | down 下 | left 左 | right 右"`
	Step         float64 `json:"step,omitempty" jsonschema:"nudge：偏移比例 0.05~0.5，默认 0.2"`
	Mode         string  `json:"mode,omitempty" jsonschema:"mode：photo 拍照 | video 录像 | low_light 智能低光 | panorama 全景"`
	ZoomFactor   float64 `json:"zoom_factor,omitempty" jsonschema:"zoom：变焦倍数，变焦镜头 2~200，红外 2~20"`
	Enable       bool    `json:"enable,omitempty" jsonschema:"split：是否开启分屏"`
	Place        string  `json:"place,omitempty" jsonschema:"look_at：目标地名（高德解析），与经纬度二选一"`
	City         string  `json:"city,omitempty" jsonschema:"look_at：地名所在城市"`
	Latitude     float64 `json:"latitude,omitempty" jsonschema:"look_at：目标纬度 WGS-84"`
	Longitude    float64 `json:"longitude,omitempty" jsonschema:"look_at：目标经度 WGS-84"`
	Height       float64 `json:"height,omitempty" jsonschema:"look_at：目标高度，相对机场（米），默认 0"`
	AbsHeight    float64 `json:"absolute_height,omitempty" jsonschema:"look_at：目标椭球高（米），填写后忽略 height"`
}

type searchIn struct {
	Keyword string `json:"keyword" jsonschema:"地名 / POI 关键字，如 深圳湾公园"`
	City    string `json:"city,omitempty" jsonschema:"城市名或 adcode，可选"`
	Limit   int    `json:"limit,omitempty" jsonschema:"返回条数，默认 10，最多 25"`
}

type geocodeIn struct {
	Address string `json:"address" jsonschema:"结构化地址，如 北京市朝阳区阜通东大街6号"`
	City    string `json:"city,omitempty" jsonschema:"城市，可选"`
}

type regeoIn struct {
	Latitude  float64 `json:"latitude" jsonschema:"纬度 WGS-84"`
	Longitude float64 `json:"longitude" jsonschema:"经度 WGS-84"`
}

type rawIn struct {
	GatewaySN string         `json:"gateway_sn" jsonschema:"网关 SN（机场或遥控器）"`
	Method    string         `json:"method" jsonschema:"上云 API services 方法名"`
	Data      map[string]any `json:"data,omitempty" jsonschema:"data 字段"`
}

func ok(v any) (*mcp.CallToolResult, any, error) { return nil, v, nil }

func add[In any](s *Server, name, title, desc string, readOnly bool, h func(ctx context.Context, in In) (any, error)) {
	ann := &mcp.ToolAnnotations{Title: title, ReadOnlyHint: readOnly}
	if !readOnly {
		destructive := true
		ann.DestructiveHint = &destructive
	}
	mcp.AddTool(s.server, &mcp.Tool{Name: name, Title: title, Description: desc, Annotations: ann},
		func(ctx context.Context, _ *mcp.CallToolRequest, in In) (*mcp.CallToolResult, any, error) {
			out, err := h(ctx, in)
			if err != nil {
				return &mcp.CallToolResult{IsError: true, Content: []mcp.Content{&mcp.TextContent{Text: err.Error()}}}, nil, nil
			}
			return ok(out)
		})
}

func (s *Server) register() {
	svc := s.svc

	add(s, "list_devices", "设备列表", "列出已接入的大疆设备（机场、飞行器、遥控器），含在线状态、型号与关键遥测摘要（位置、模式、电量、舱盖状态等）。", true,
		func(ctx context.Context, in listDevicesIn) (any, error) {
			list, err := svc.ListDevices(in.OnlineOnly)
			return map[string]any{"devices": list}, err
		})

	add(s, "get_device", "设备详情", "获取单个设备的详细信息与实时遥测（OSD）摘要，可选返回完整原始 OSD/state。", true,
		func(ctx context.Context, in getDeviceIn) (any, error) { return svc.GetDevice(in.SN, in.IncludeRaw) })

	add(s, "list_cameras", "可直播相机", "列出设备当前可直播的相机（来自设备上报的 live_capacity）以及按后台配置生成的播放地址。", true,
		func(ctx context.Context, in snIn) (any, error) {
			c, err := svc.Cameras(in.SN)
			return map[string]any{"cameras": c}, err
		})

	add(s, "get_live_streams", "直播列表", "列出通过本平台开启的直播流（推流地址、播放地址 flv/hls/webrtc/rtmp）。", true,
		func(ctx context.Context, _ empty) (any, error) { return map[string]any{"streams": svc.Lives()}, nil })

	add(s, "start_live", "开启直播", "让设备按后台配置的推流地址开始推流（live_start_push），返回推流地址和可直接播放的地址。", false,
		func(ctx context.Context, in startLiveIn) (any, error) {
			return svc.StartLive(ctx, actorFrom(ctx), service.StartLiveInput{SN: in.SN, CameraIndex: in.CameraIndex, VideoIndex: in.VideoIndex, Quality: in.VideoQuality})
		})

	add(s, "stop_live", "停止直播", "停止设备推流（live_stop_push）。", false,
		func(ctx context.Context, in liveRefIn) (any, error) {
			return map[string]any{"ok": true}, svc.StopLive(ctx, actorFrom(ctx), in.SN, in.CameraIndex, in.VideoIndex)
		})

	add(s, "set_live_quality", "设置直播清晰度", "调整直播清晰度（live_set_quality）。", false,
		func(ctx context.Context, in liveQualityIn) (any, error) {
			return map[string]any{"ok": true}, svc.SetLiveQuality(ctx, actorFrom(ctx), in.SN, in.CameraIndex, in.VideoIndex, in.VideoQuality)
		})

	add(s, "switch_live_lens", "切换直播镜头", "切换直播镜头 wide/zoom/ir（live_lens_change）。", false,
		func(ctx context.Context, in lensIn) (any, error) {
			return map[string]any{"ok": true}, svc.SwitchLens(ctx, actorFrom(ctx), in.SN, in.CameraIndex, in.VideoIndex, in.Lens)
		})

	actions := make([]string, 0, len(dji.DockMethods))
	for k, v := range dji.DockMethods {
		actions = append(actions, fmt.Sprintf("%s(%s)", k, v))
	}
	sort.Strings(actions)
	add(s, "dock_control", "机场控制", "向机场下发远程调试/控制指令。多数指令需先执行 debug_mode_open 进入远程调试模式，且飞行器作业中不可用。可用 action: "+strings.Join(actions, "; "), false,
		func(ctx context.Context, in dockControlIn) (any, error) {
			if err := s.requireControl(); err != nil {
				return nil, err
			}
			rep, err := svc.DockControl(ctx, actorFrom(ctx), in.DockSN, in.Action, in.Data)
			if err != nil {
				return nil, err
			}
			return map[string]any{"ok": true, "reply": rep, "hint": "指令已被设备接受，执行进度可通过 get_recent_events 查看同名事件"}, nil
		})

	add(s, "list_waylines", "航线列表", "列出后台已上传的航线文件（KMZ），用于创建飞行任务。", true,
		func(ctx context.Context, _ empty) (any, error) {
			l, err := svc.St.ListWaylines()
			return map[string]any{"waylines": l}, err
		})

	add(s, "create_flight_task", "创建飞行任务", "使用指定航线让机场执行飞行任务（flighttask_prepare + flighttask_execute）。task_type=0 立即起飞；task_type=1 定时执行。", false,
		func(ctx context.Context, in createTaskIn) (any, error) {
			if err := s.requireControl(); err != nil {
				return nil, err
			}
			return svc.CreateFlightTask(ctx, actorFrom(ctx), service.CreateTaskInput{
				DockSN: in.DockSN, WaylineID: in.WaylineID, Name: in.Name, TaskType: in.TaskType, ExecuteTime: in.ExecuteTime,
				RthAltitude: in.RthAltitude, OutOfControlAction: in.OutOfControlAction, RthMode: in.RthMode, WaylinePrecisionType: in.WaylinePrecisionType,
			})
		})

	add(s, "flight_task_control", "任务控制", "航线任务控制：pause 暂停、recovery 恢复、undo 取消(需 flight_ids)、return_home 一键返航、return_home_cancel 取消返航。", false,
		func(ctx context.Context, in flightControlIn) (any, error) {
			if err := s.requireControl(); err != nil {
				return nil, err
			}
			return map[string]any{"ok": true}, svc.FlightControl(ctx, actorFrom(ctx), in.DockSN, in.Action, in.FlightIDs)
		})

	add(s, "list_flight_tasks", "任务列表", "列出飞行任务及其状态与进度。", true,
		func(ctx context.Context, in listTasksIn) (any, error) {
			if in.Limit == 0 {
				in.Limit = 20
			}
			l, err := svc.St.ListFlightTasks(in.DockSN, in.Limit)
			return map[string]any{"tasks": l}, err
		})

	add(s, "get_flight_task", "任务详情", "获取单个飞行任务的状态与进度。", true,
		func(ctx context.Context, in flightIDIn) (any, error) { return svc.St.GetFlightTask(in.FlightID) })

	add(s, "list_media", "媒体文件", "列出设备上传到 OSS 的媒体文件（照片/视频），含对象 Key、拍摄位置等元数据与访问链接。", true,
		func(ctx context.Context, in listMediaIn) (any, error) {
			if in.Limit == 0 {
				in.Limit = 50
			}
			l, err := svc.MediaWithURL(in.GatewaySN, in.FlightID, in.Limit)
			return map[string]any{"media": l}, err
		})

	add(s, "list_hms_alerts", "HMS 告警", "查询设备健康管理系统（HMS）告警记录。", true,
		func(ctx context.Context, in listHMSIn) (any, error) {
			if in.Limit == 0 {
				in.Limit = 50
			}
			l, err := svc.St.ListHMS(in.GatewaySN, in.MinLevel, in.Limit)
			return map[string]any{"alerts": l}, err
		})

	add(s, "get_recent_events", "最近事件", "查看设备最近上报的事件（events/requests），如指令执行进度、任务进度、直播状态。", true,
		func(ctx context.Context, in eventsIn) (any, error) {
			if in.Limit == 0 {
				in.Limit = 30
			}
			return map[string]any{"events": svc.RecentEvents(in.GatewaySN, in.Method, in.Limit)}, nil
		})

	add(s, "get_platform_info", "平台信息", "查看平台状态：MQTT 连接、工作空间、直播推流/播放模板、OSS 存储（不含密钥）。", true,
		func(ctx context.Context, _ empty) (any, error) {
			cfg := svc.Settings.Get()
			st, _, _ := svc.Hub.Summary()
			return map[string]any{
				"version": s.version,
				"mqtt":    map[string]any{"status": st, "brokers": svc.Hub.Statuses()},
				"workspace": map[string]any{
					"workspace_id": cfg.Platform.WorkspaceID, "organization_name": cfg.Platform.OrganizationName,
				},
				"live": map[string]any{
					"url_type": cfg.Live.URLType, "push_template": cfg.Live.PushTemplate, "play_flv": cfg.Live.PlayFLV,
					"play_hls": cfg.Live.PlayHLS, "play_webrtc": cfg.Live.PlayWebRTC, "play_rtmp": cfg.Live.PlayRTMP,
				},
				"oss": map[string]any{
					"provider": cfg.OSS.Provider, "endpoint": cfg.OSS.Endpoint, "bucket": cfg.OSS.Bucket,
					"region": cfg.OSS.Region, "object_key_prefix": cfg.OSS.ObjectKeyPrefix, "public_url": cfg.OSS.PublicURL,
				},
				"control_enabled": cfg.MCP.AllowControl,
				"amap_enabled":    cfg.Map.AmapKey != "",
			}, nil
		})

	add(s, "get_dock_safety_params", "机场安全参数", "查看机场的安全起飞参数（安全起飞高度、返航高度、指点飞行高度、失控动作、最大速度、风速/电量/降雨起飞限制等），航线任务和一键起飞会使用这些参数。", true,
		func(ctx context.Context, in dockRefIn) (any, error) { return svc.GetDockParams(in.DockSN) })

	add(s, "get_flight_status", "飞行状态与起飞前检查", "获取机场与其飞行器的实时状态、机场安全参数、起飞前检查清单（风速、降雨、电量、机场空闲、飞机在舱）和最近事件。起飞前建议先调用。", true,
		func(ctx context.Context, in dockRefIn) (any, error) { return svc.FlightStatus(in.DockSN) })

	add(s, "takeoff_to_point", "一键起飞到目标点", "让机场内飞行器按该机场的安全起飞参数起飞并飞往目标点（先抢夺飞行控制权，再下发 takeoff_to_point）。目标可直接给 WGS-84 经纬度，或给地名由高德解析。起飞前会按机场安全参数检查风速、降雨、电量、机场空闲、飞机在舱、最大飞行距离与最大高度。", false,
		func(ctx context.Context, in takeoffIn) (any, error) {
			if err := s.requireControl(); err != nil {
				return nil, err
			}
			var place any
			if in.Latitude == 0 && in.Longitude == 0 {
				if in.Place == "" {
					return nil, errors.New("请提供 latitude/longitude 或 place")
				}
				p, err := svc.LocatePlace(ctx, in.Place, in.City)
				if err != nil {
					return nil, err
				}
				in.Latitude, in.Longitude, place = p.Latitude, p.Longitude, p
			}
			out, err := svc.TakeoffToPoint(ctx, actorFrom(ctx), service.TakeoffInput{DockSN: in.DockSN, Latitude: in.Latitude, Longitude: in.Longitude,
				Height: in.Height, AbsoluteHeight: in.AbsoluteHeight, MaxSpeed: in.MaxSpeed, Simulate: in.Simulate})
			if err != nil {
				return nil, err
			}
			if place != nil {
				out["place"] = place
			}
			return out, nil
		})

	add(s, "fly_to_point", "指点飞行", "让已在空中的飞行器飞往目标点（fly_to_point，需已获得飞行控制权，通常在 takeoff_to_point 之后使用）。支持经纬度或地名。", false,
		func(ctx context.Context, in takeoffIn) (any, error) {
			if err := s.requireControl(); err != nil {
				return nil, err
			}
			if in.Latitude == 0 && in.Longitude == 0 {
				if in.Place == "" {
					return nil, errors.New("请提供 latitude/longitude 或 place")
				}
				p, err := svc.LocatePlace(ctx, in.Place, in.City)
				if err != nil {
					return nil, err
				}
				in.Latitude, in.Longitude = p.Latitude, p.Longitude
			}
			return svc.FlyToPoint(ctx, actorFrom(ctx), in.DockSN, in.Latitude, in.Longitude, in.Height, in.AbsoluteHeight, in.MaxSpeed)
		})

	add(s, "fly_to_point_stop", "停止指点飞行", "停止当前指点飞行（fly_to_point_stop），飞行器悬停。", false,
		func(ctx context.Context, in dockRefIn) (any, error) {
			if err := s.requireControl(); err != nil {
				return nil, err
			}
			return map[string]any{"ok": true}, svc.FlyToPointStop(ctx, actorFrom(ctx), in.DockSN)
		})

	add(s, "get_payloads", "飞行器相机负载", "列出机场所挂飞行器的相机负载（payload_index）及其状态：相机模式、录像状态、变焦倍数、云台俯仰/偏航角。", true,
		func(ctx context.Context, in dockRefIn) (any, error) {
			ps, err := svc.Payloads(in.DockSN)
			return map[string]any{"payloads": ps}, err
		})

	add(s, "camera_control", "云台与相机控制", "控制飞行器云台和相机：镜头回中/向下（gimbal_reset）、上下左右微调、对准画面点（camera_aim）、对准经纬度或地名（camera_look_at）、拍照、录像、切换模式、变焦、分屏。需要飞行器在空中，且平台持有负载控制权（可设 grab_authority=true 先抢夺）。", false,
		func(ctx context.Context, in cameraIn) (any, error) {
			if err := s.requireControl(); err != nil {
				return nil, err
			}
			if in.Action == "look_at" && in.Place != "" && in.Latitude == 0 && in.Longitude == 0 {
				p, err := svc.LocatePlace(ctx, in.Place, in.City)
				if err != nil {
					return nil, err
				}
				in.Latitude, in.Longitude = p.Latitude, p.Longitude
			}
			return svc.CameraControl(ctx, actorFrom(ctx), in.DockSN, service.CameraInput{
				Action: in.Action, PayloadIndex: in.PayloadIndex, GrabFirst: in.GrabFirst, ResetMode: in.ResetMode,
				CameraType: in.CameraType, Locked: in.Locked, X: in.X, Y: in.Y, Direction: in.Direction, Step: in.Step,
				Mode: in.Mode, ZoomFactor: in.ZoomFactor, Enable: in.Enable, Latitude: in.Latitude, Longitude: in.Longitude,
				Height: in.Height, AbsHeight: in.AbsHeight,
			})
		})

	add(s, "search_place", "地名搜索", "通过高德地图搜索地名/POI，返回名称、地址以及 WGS-84（用于无人机）和 GCJ-02（用于高德地图）坐标。", true,
		func(ctx context.Context, in searchIn) (any, error) {
			r, err := svc.SearchPlace(ctx, in.Keyword, in.City, in.Limit)
			return map[string]any{"places": r}, err
		})

	add(s, "geocode", "地名转经纬度", "把地址/地名解析为经纬度（高德地理编码），返回 WGS-84 与 GCJ-02 坐标。", true,
		func(ctx context.Context, in geocodeIn) (any, error) {
			r, err := svc.Geocode(ctx, in.Address, in.City)
			return map[string]any{"results": r}, err
		})

	add(s, "reverse_geocode", "经纬度转地址", "把 WGS-84 经纬度解析为地址（高德逆地理编码）。", true,
		func(ctx context.Context, in regeoIn) (any, error) {
			return svc.ReverseGeocode(ctx, in.Latitude, in.Longitude)
		})

	add(s, "send_service_command", "发送原始指令", "向网关发送任意上云 API services 指令并等待 services_reply（需后台开启 allow_raw_command）。", false,
		func(ctx context.Context, in rawIn) (any, error) {
			if !svc.Settings.Get().MCP.AllowRawCommand {
				return nil, errors.New("原始指令已在后台关闭 (allow_raw_command=false)")
			}
			if err := s.requireControl(); err != nil {
				return nil, err
			}
			rep, err := svc.CallService(ctx, actorFrom(ctx), in.GatewaySN, in.Method, in.Data)
			if err != nil && rep == nil {
				return nil, err
			}
			return map[string]any{"reply": rep, "error": errString(err)}, nil
		})
}

func errString(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}
