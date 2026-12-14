# dji-dock-mcp

**大疆上云 API（DJI Cloud API）平台 + MCP 服务**：Go 后端 + React 管理后台，单个二进制即可接入大疆机场，
并通过 [MCP（Model Context Protocol）](https://modelcontextprotocol.io) 把机场能力开放给 Claude、Cursor 等 AI 客户端。

- 后台可配置 **推流地址**、**播放地址**（FLV / HLS / WebRTC / RTMP 模板）、**OSS 存储**（阿里云 / AWS S3 / MinIO，支持 STS 临时凭证）
- 对外提供 **MCP 服务**（Streamable HTTP，API Key 鉴权），可查询设备、开直播拿播放地址、控制机场、下发航线任务
- 可配置 **多个 MQTT Broker** 同时连接（如多个站点），指令自动发往设备所在的 Broker；也自带内置 Broker
- 机场 **别名**、每个机场的 **安全飞行参数**（安全起飞高度、返航高度、失控动作、风速/降雨/电量起飞限制等）
- 接入 **高德地图**：地名 / POI 搜索、地名转经纬度、逆地理编码，自动 GCJ-02 → WGS-84，可"起飞前往某地"
- SQLite 存储，无需 CGO

> 参考：[guipie/dji_vue](https://github.com/guipie/dji_vue)、大疆官方 [Cloud API 文档](https://developer.dji.com/doc/cloud-api-tutorial/cn/) 与 [DJI-Cloud-API-Demo](https://github.com/dji-sdk/DJI-Cloud-API-Demo) 的协议定义。

## 架构

```
                 ┌──────────────────────── dji-dock-mcp ────────────────────────┐
 DJI Dock / M3D  │  内置 MQTT Broker (:1883)  ←→  MQTT 网关（上云协议 thing/sys）   │
 ──── MQTT ────► │        │                         │                             │
                 │        ▼                         ▼                             │
                 │  设备上下线 / OSD / 事件      Service（直播、机场控制、航线任务） │
                 │  requests 应答（绑定/STS/航线）   │                             │
                 │        │                         ├── 管理后台 REST API (/api)   │
                 │     SQLite ◄────────────────────┤── React 管理后台 (/)         │
                 │                                  └── MCP Server (/mcp)  ◄────── AI 客户端
                 └──────────────────────────────────────────────────────────────┘
       设备推流 ──► SRS / ZLMediaKit（推流地址模板）──► 播放地址模板 ──► 浏览器 / MCP 调用方
       设备上传 ──► OSS / S3 / MinIO（storage_config_get 下发 STS）──► file_upload_callback 入库
```

| 目录 | 说明 |
| --- | --- |
| `cmd/dji-dock-mcp` | 主程序 |
| `cmd/dock-simulator` | 机场模拟器（Dock 2 + M3D），无硬件也能联调 |
| `internal/dji` | 上云 API 协议：消息封装、Topic、MQTT 网关（tid 关联 services_reply） |
| `internal/service` | 业务：设备/遥测、requests 应答、直播、机场控制、航线任务、媒体、HMS |
| `internal/oss` | `storage_config_get` 凭证：阿里云 STS、AWS/MinIO AssumeRole、静态 AK |
| `internal/mcpserver` | MCP 工具定义（官方 Go SDK，Streamable HTTP） |
| `internal/api` | 管理后台 API、登录鉴权、静态资源 |
| `internal/broker` | 内置 MQTT Broker（mochi-mqtt） |
| `web` | React 19 + Ant Design 5 管理后台（构建产物嵌入二进制） |

## 快速开始

### Docker Compose

```bash
ADMIN_PASSWORD='YourStrongPass' docker compose up -d --build
```

打开 `http://<服务器IP>:8080`，用 `admin / YourStrongPass` 登录。compose 只包含本程序，流媒体服务器（SRS / ZLMediaKit）
和对象存储（阿里云 OSS / MinIO）请自行部署，然后在后台填写地址。

### 源码编译

需要 Go 1.26+、Node 20.19+：

```bash
make web      # 构建前端（输出到 web/dist，会被嵌入二进制）
make build    # 输出 bin/dji-dock-mcp、bin/dock-simulator
./bin/dji-dock-mcp -admin-password 'YourStrongPass'
```

首次启动若未指定管理员密码，会随机生成并打印在日志中。忘记密码：`dji-dock-mcp -reset-admin-password 新密码`。

### 启动参数 / 环境变量

| 参数 | 环境变量 | 默认值 | 说明 |
| --- | --- | --- | --- |
| `-http` | `HTTP_ADDR` | `:8080` | 管理后台、API、`/mcp`、航线下载 |
| `-data` | `DATA_DIR` | `./data` | SQLite 数据库与航线文件 |
| `-mqtt-embedded` | `MQTT_EMBEDDED` | `true` | 是否启用内置 MQTT Broker |
| `-mqtt-addr` | `MQTT_EMBEDDED_ADDR` | `:1883` | 内置 Broker TCP 端口 |
| `-mqtt-ws-addr` | `MQTT_EMBEDDED_WS_ADDR` | 空 | 内置 Broker WebSocket 端口 |
| `-admin-user` / `-admin-password` | `ADMIN_USERNAME` / `ADMIN_PASSWORD` | `admin` / 随机 | 首次启动创建的管理员 |
| `-log-level` | `LOG_LEVEL` | `info` | 日志级别 |

其余配置都在管理后台里修改，保存后立即生效（MQTT 修改后自动重连）。

## 后台配置

| 页面 | 配置项 |
| --- | --- |
| 系统配置 → **直播推流** | 推流协议 `url_type`（RTMP / WHIP / GB28181 / Agora）、**推流地址模板**、**播放地址模板**（FLV/HLS/WebRTC/RTMP）、默认清晰度。模板变量：`{sn}` `{gateway}` `{camera}` `{video}` `{stream}`（= `{sn}_{camera}`） |
| 系统配置 → **OSS 存储** | 类型（ali/aws/minio）、Endpoint、Bucket、Region、AK/SK、凭证方式（STS 推荐 / 静态）、RoleArn、有效期、对象前缀、**媒体访问地址前缀**，可一键测试获取凭证 |
| 系统配置 → **平台与 MQTT** | **多个 MQTT Broker**（名称、地址、账号、启用开关、实时连接状态）、指令超时；App ID/Key/License、NTP、组织 ID、组织名、绑定码、是否自动接受绑定、**平台对外地址** |
| 系统配置 → **内置 MQTT** | 内置 Broker 的 **接入账号管理**（新建 / 改密 / 启用禁用 / 删除，角色：设备 或 平台，可限制只允许指定网关 SN）、**在线客户端** 列表与踢下线 |
| 系统配置 → **高德地图** | 高德 Web 服务 Key、数字签名私钥（可选）、默认城市 |
| **设备管理** | 设置机场 **别名**（唯一，MCP 中可用别名代替 SN）；机场行的「安全飞行参数」「飞行调试」按钮；直播预览、远程调试 |
| **飞行调试** | 选择机场：机场与飞行器实时状态、**起飞前检查清单**、目标点（经纬度 / 地名搜索）、远程调试开关、抢夺控制权、**一键起飞（支持模拟飞行）**、指点飞行 / 停止、返航 / 取消返航、**云台与相机控制**（镜头回中 / 向下 / 偏航回中 / 俯仰向下、上下左右微调、对准目标点、拍照、录像、切换模式、变焦、分屏）、最近事件，右侧直接编辑该机场的 **安全飞行参数** |
| **地名搜索** | 地名 / POI 搜索、地址转经纬度、经纬度转地址，结果可一键「起飞前往」 |
| **MCP 服务** | 开关、是否要求 API Key、是否允许控制类工具、是否允许原始指令；API Key 管理；客户端接入示例 |

示例（SRS）：

- 推流：`rtmp://192.168.1.10:1935/live/{stream}`
- FLV：`http://192.168.1.10:8088/live/{stream}.flv`
- HLS：`http://192.168.1.10:8088/live/{stream}.m3u8`
- WebRTC：`webrtc://192.168.1.10/live/{stream}`

## 机场接入

1. 在 [大疆开发者网站](https://developer.dji.com/) 创建应用，把 App ID / Key / License 填到「平台与 MQTT」。
2. 「平台与 MQTT」里确认 **组织 ID**；「内置 MQTT」里为机场建接入账号（首次启动自动创建 `dock / dock123456`，请修改密码或删除）。
3. 用 DJI Pilot 2 连接机场，进入 **机场设置 → 云服务 / 上云 API**（不同固件入口名称略有不同），填写：
   - MQTT 网关地址：`tcp://<服务器IP>:1883`，账号密码为上面的设备接入账号
   - 组织 ID、绑定码（若配置了）、设备名称
4. 机场连接后会依次请求 `config`、`airport_organization_get`、`airport_organization_bind`，平台自动应答并入库，
   随后设备上报 `update_topo`、OSD，即可在「设备管理」看到机场与飞行器在线。
5. 「平台对外地址」需要机场可访问，航线文件以 `<平台对外地址>/files/waylines/<id>.kmz` 下发。

已处理的上云协议：

| 方向 | 内容 |
| --- | --- |
| 设备 → 平台 | `sys/product/+/status`（update_topo 上下线）、`osd`、`state`（固件版本、live_capacity）、`events`（flighttask_progress、file_upload_callback、hms、flighttask_ready、各类指令进度，`need_reply` 自动回复）、`requests`（config、airport_bind_status、airport_organization_get、airport_organization_bind、storage_config_get、flighttask_resource_get、flight_areas_get） |
| 平台 → 设备 | `services`：live_start_push / live_stop_push / live_set_quality / live_lens_change、debug_mode_open/close、cover_open/close、drone_open/close、device_reboot、charge_open/close、putter_open/close、supplement_light_open/close、drone_format、device_format、return_home / return_home_cancel、flighttask_prepare / execute / pause / recovery / undo，以及任意原始 services 指令 |

## 多个 MQTT Broker

每个 Broker 都会被同时连接。平台会记住每台设备是从哪个 Broker 上报的，下发指令、回复设备请求时自动走同一个 Broker；
因此不同站点的机场可以接入不同的 EMQX / 内置 Broker。旧版本的单 Broker 配置会在启动时自动迁移为「默认 Broker」。

## 内置 MQTT 与账号

默认启用内置 MQTT Broker（`-mqtt-embedded`），机场可直接连本程序，无需另装 EMQX。账号在后台「系统配置 → 内置 MQTT」管理：

- 密码加盐哈希存储（PBKDF2-SHA256），修改密码或禁用账号会立即断开该账号的连接
- **设备** 角色可填写「允许的设备 SN」（网关 / 机场 SN），只能收发 `thing/product/{sn}/…`、`sys/product/{sn}/…`，机场下挂的飞行器自动放行；留空则不限制
- **平台** 角色拥有全部主题权限；「平台与 MQTT」里指向本机内置 Broker 的连接账号自动拥有平台权限
- 在线客户端列表显示 Client ID、账号、来源 IP、连接时间，可踢下线
- 旧版本设置里的设备账号会在启动时自动迁移为账号表中的一条记录

## 安全飞行参数

每个机场单独保存，未设置时使用默认值：

| 参数 | 默认 | 用途 |
| --- | --- | --- |
| 安全起飞高度 | 100 m | takeoff_to_point |
| 返航高度 / 返航模式 | 100 m / 设定高度 | 航线任务、一键起飞 |
| 指点飞行高度 / 模式 / 失联动作 | 100 m / 设定高度 / 执行遥控器失控动作 | 一键起飞、指点飞行 |
| 遥控器失控动作 | 返航 | 一键起飞 |
| 航线失控动作 / 航线中失联 | 返航 / 退出航线执行失控动作 | 航线任务 |
| 航线精度 | 不下发 | 航线任务（GNSS / RTK） |
| 最大速度 | 12 m/s | 一键起飞、指点飞行 |
| 起飞最低电量 / 最大风速 / 降雨禁飞 | 30% / 12 m/s / 是 | 立即执行的航线任务和一键起飞前的安全检查（取机场 OSD） |
| 起飞前要求机场空闲且飞机在舱 | 是 | 一键起飞前检查 |
| 最大飞行距离 / 最大相对高度 | 5000 m / 300 m | 一键起飞、指点飞行的目标点限制（0 表示不限制） |

「飞行调试」页的一键起飞默认开启 **模拟飞行**（`simulate_mission`，Dock 2/3 支持，飞机不会真实起飞），关闭后才会真实起飞。

目标高度按「机场椭球高（OSD `height`）+ 相对高度」换算；也可直接传 `absolute_height`（椭球高）。

## MCP 服务

地址：`http://<平台对外地址>/mcp`（Streamable HTTP）。在「MCP 服务」页新建 API Key，客户端带上
`Authorization: Bearer <key>`（也支持 `X-API-Key` 头或 `?key=` 参数）。

Claude Code：

```bash
claude mcp add --transport http dji-dock http://192.168.1.10:8080/mcp --header "Authorization: Bearer dmcp_xxx"
```

JSON 配置（Cursor / Claude Desktop 等支持 HTTP 的客户端）：

```json
{
  "mcpServers": {
    "dji-dock": {
      "type": "http",
      "url": "http://192.168.1.10:8080/mcp",
      "headers": { "Authorization": "Bearer dmcp_xxx" }
    }
  }
}
```

| 工具 | 说明 | 类型 |
| --- | --- | --- |
| `list_devices` | 设备列表、在线状态、遥测摘要（模式、舱盖、电量、位置…） | 查询 |
| `get_device` | 设备详情，可选返回原始 OSD/state | 查询 |
| `list_cameras` | 可直播相机及按模板生成的播放地址 | 查询 |
| `start_live` / `stop_live` | 开始 / 停止推流，返回推流地址与播放地址 | 控制 |
| `set_live_quality` / `switch_live_lens` | 清晰度、镜头（wide/zoom/ir） | 控制 |
| `get_live_streams` | 当前直播 | 查询 |
| `dock_control` | 机场远程调试 / 控制指令 | 控制 |
| `list_waylines` | 航线列表 | 查询 |
| `create_flight_task` | 立即 / 定时执行航线任务 | 控制 |
| `flight_task_control` | 暂停、恢复、取消、返航、取消返航 | 控制 |
| `list_flight_tasks` / `get_flight_task` | 任务状态与进度 | 查询 |
| `list_media` | 媒体文件及访问链接 | 查询 |
| `list_hms_alerts` | HMS 告警 | 查询 |
| `get_recent_events` | 最近设备事件 | 查询 |
| `get_dock_safety_params` | 机场安全飞行参数 | 查询 |
| `get_payloads` | 飞行器相机负载（payload_index）与相机模式、录像状态、变焦、云台角度 | 查询 |
| `camera_control` | 云台与相机：`gimbal_reset`（recenter 回中 / down 向下 / yaw_recenter / pitch_down）、`nudge` 上下左右微调、`aim` 对准画面点、`look_at` 对准经纬度或地名、`photo`、`recording_start/stop`、`mode`、`zoom`、`split`；`grab_authority=true` 先抢夺负载控制权 | 控制 |
| `get_flight_status` | 机场 + 飞行器实时状态、安全参数、起飞前检查清单、最近事件 | 查询 |
| `takeoff_to_point` | 一键起飞到目标点（经纬度或地名），使用机场安全参数并做起飞前检查，可 `simulate` 模拟飞行 | 控制 |
| `fly_to_point` / `fly_to_point_stop` | 空中指点飞行 / 停止 | 控制 |
| `search_place` | 高德地名 / POI 搜索（返回 WGS-84 与 GCJ-02） | 查询 |
| `geocode` / `reverse_geocode` | 地址转经纬度 / 经纬度转地址 | 查询 |
| `get_platform_info` | 平台、MQTT 连接、直播模板、OSS（不含密钥） | 查询 |
| `send_service_command` | 任意 services 指令（默认关闭） | 控制 |

所有 `sn` / `dock_sn` 参数都可以填设备别名（如「1号机场」）。所有控制操作（后台或 MCP 发起）都会写入「事件与审计 → 指令审计」。关闭「允许控制类工具」后 MCP 只能查询。

## 本地联调（无需硬件）

```bash
./bin/dji-dock-mcp -admin-password admin12345 &
./bin/dock-simulator -broker tcp://127.0.0.1:1883 -user dock -pass dock123456
```

模拟器会完成绑定流程、上报 OSD / live_capacity / HMS，响应开舱、直播、航线任务等指令，并在任务结束后模拟媒体上传回调。

## 开发

```bash
go run ./cmd/dji-dock-mcp -data ./data      # 后端 :8080
cd web && npm install && npm run dev        # 前端 :5173（代理到 :8080）
go test ./...
```

## 说明与限制

- 目前面向 **机场（Dock 1/2/3）** 场景；Pilot 2 遥控器上云所需的 HTTP/WebSocket + JSBridge 接口、DRC 指令飞行、固件升级、自定义飞行区未实现，可通过 `send_service_command` 发送原始指令。
- 直播状态保存在内存，服务重启后需重新开启直播；`live_capacity` 会持久化。
- 航线文件保存在本地 `DATA_DIR/waylines` 并由平台提供下载，需保证机场能访问「平台对外地址」。
- MinIO 使用 STS 时需使用非 root 的普通用户 AK/SK（MinIO 的 AssumeRole 要求），或者选择「直接下发长期 AK/SK」。
- 控制类指令会让真实设备动作，生产环境请务必修改默认密码、开启 API Key，并按需关闭控制类工具。

## License

Apache-2.0
