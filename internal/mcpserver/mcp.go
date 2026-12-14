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
	SN string `json:"sn" jsonschema:"设备序列号 (机场或飞行器 SN)"`
}

type getDeviceIn struct {
	SN         string `json:"sn" jsonschema:"设备序列号"`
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
	DockSN string         `json:"dock_sn" jsonschema:"机场 SN"`
	Action string         `json:"action" jsonschema:"指令，见工具描述中的列表"`
	Data   map[string]any `json:"data,omitempty" jsonschema:"可选的指令参数"`
}

type createTaskIn struct {
	DockSN               string `json:"dock_sn" jsonschema:"机场 SN"`
	WaylineID            string `json:"wayline_id" jsonschema:"航线 ID（list_waylines 获取）"`
	Name                 string `json:"name,omitempty" jsonschema:"任务名称"`
	TaskType             int    `json:"task_type,omitempty" jsonschema:"0 立即执行(默认)，1 定时执行"`
	ExecuteTime          int64  `json:"execute_time,omitempty" jsonschema:"定时任务执行时间，Unix 毫秒时间戳"`
	RthAltitude          int    `json:"rth_altitude,omitempty" jsonschema:"返航高度(米)，默认 100"`
	OutOfControlAction   int    `json:"out_of_control_action,omitempty" jsonschema:"失控动作 0返航 1悬停 2降落，默认 0"`
	RthMode              *int   `json:"rth_mode,omitempty" jsonschema:"返航模式 0智能高度 1设定高度（可选）"`
	WaylinePrecisionType *int   `json:"wayline_precision_type,omitempty" jsonschema:"航线精度 0 GNSS 1 高精度RTK（可选）"`
}

type flightControlIn struct {
	DockSN    string   `json:"dock_sn" jsonschema:"机场 SN"`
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
			st, lastErr, broker := svc.GW.Status()
			return map[string]any{
				"version": s.version,
				"mqtt":    map[string]any{"status": st, "error": lastErr, "broker": broker},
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
			}, nil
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
