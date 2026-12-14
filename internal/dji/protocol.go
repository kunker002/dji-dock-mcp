// Package dji implements the DJI Cloud API (上云 API) MQTT protocol.
package dji

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
)

// Message is the common envelope of every Cloud API MQTT payload.
type Message struct {
	TID       string          `json:"tid"`
	BID       string          `json:"bid"`
	Timestamp int64           `json:"timestamp"`
	Gateway   string          `json:"gateway,omitempty"`
	Method    string          `json:"method,omitempty"`
	NeedReply int             `json:"need_reply,omitempty"`
	Data      json.RawMessage `json:"data"`
}

func NewMessage(gateway, method string, data any) (*Message, error) {
	b, err := json.Marshal(data)
	if err != nil {
		return nil, err
	}
	if data == nil {
		b = []byte("{}")
	}
	return &Message{
		TID:       uuid.NewString(),
		BID:       uuid.NewString(),
		Timestamp: time.Now().UnixMilli(),
		Gateway:   gateway,
		Method:    method,
		Data:      b,
	}, nil
}

// Reply builds a *_reply message sharing tid/bid with the request.
func (m *Message) Reply(data any) *Message {
	b, _ := json.Marshal(data)
	return &Message{TID: m.TID, BID: m.BID, Timestamp: time.Now().UnixMilli(), Gateway: m.Gateway, Method: m.Method, Data: b}
}

// Topic helpers.
const (
	TopicOSD      = "osd"
	TopicState    = "state"
	TopicServices = "services"
	TopicEvents   = "events"
	TopicRequests = "requests"
	TopicStatus   = "status"
	TopicProperty = "property/set"
)

func ThingTopic(sn, suffix string) string { return "thing/product/" + sn + "/" + suffix }
func SysTopic(sn, suffix string) string   { return "sys/product/" + sn + "/" + suffix }

// ParseTopic splits "thing/product/{sn}/osd" into ("thing", sn, "osd").
func ParseTopic(t string) (kind, sn, suffix string, ok bool) {
	p := strings.SplitN(t, "/", 4)
	if len(p) != 4 || p[1] != "product" {
		return "", "", "", false
	}
	return p[0], p[2], p[3], true
}

// Device domain values.
const (
	DomainDrone   = 0
	DomainPayload = 1
	DomainRC      = 2
	DomainDock    = 3
)

var modelNames = map[string]string{
	"3-1-0":   "DJI Dock",
	"3-2-0":   "DJI Dock 2",
	"3-3-0":   "DJI Dock 3",
	"0-60-0":  "Matrice 300 RTK",
	"0-89-0":  "Matrice 350 RTK",
	"0-67-0":  "Matrice 30",
	"0-67-1":  "Matrice 30T",
	"0-77-0":  "Mavic 3E",
	"0-77-1":  "Mavic 3T",
	"0-77-2":  "Mavic 3M",
	"0-91-0":  "Matrice 3D",
	"0-91-1":  "Matrice 3TD",
	"0-99-0":  "Matrice 4E",
	"0-99-1":  "Matrice 4T",
	"0-100-0": "Matrice 4D",
	"0-100-1": "Matrice 4TD",
	"2-56-0":  "DJI Smart Controller Enterprise",
	"2-119-0": "DJI RC Plus",
	"2-144-0": "DJI RC Pro Enterprise",
	"2-174-0": "DJI RC Plus 2",
}

func ModelKey(domain, typ, sub int) string { return fmt.Sprintf("%d-%d-%d", domain, typ, sub) }

func ModelName(domain, typ, sub int) string {
	if n, ok := modelNames[ModelKey(domain, typ, sub)]; ok {
		return n
	}
	return ModelKey(domain, typ, sub)
}

// FlexInt accepts both JSON numbers and numeric strings. Real docks report
// update_topo domain as a string ("3") while type/sub_type are numbers.
type FlexInt int

func (f *FlexInt) UnmarshalJSON(b []byte) error {
	s := strings.Trim(strings.TrimSpace(string(b)), `"`)
	if s == "" || s == "null" {
		*f = 0
		return nil
	}
	n, err := strconv.Atoi(s)
	if err != nil {
		v, ferr := strconv.ParseFloat(s, 64)
		if ferr != nil {
			return fmt.Errorf("invalid integer %q", s)
		}
		n = int(v)
	}
	*f = FlexInt(n)
	return nil
}

// UpdateTopo is the payload of sys/product/{sn}/status method=update_topo.
type UpdateTopo struct {
	Domain       FlexInt `json:"domain"`
	Type         FlexInt `json:"type"`
	SubType      FlexInt `json:"sub_type"`
	DeviceSecret string  `json:"device_secret"`
	Nonce        string  `json:"nonce"`
	ThingVersion string  `json:"thing_version"`
	SubDevices   []struct {
		SN           string  `json:"sn"`
		Domain       FlexInt `json:"domain"`
		Type         FlexInt `json:"type"`
		SubType      FlexInt `json:"sub_type"`
		Index        string  `json:"index"`
		DeviceSecret string  `json:"device_secret"`
		Nonce        string  `json:"nonce"`
		ThingVersion string  `json:"thing_version"`
	} `json:"sub_devices"`
}

// LiveCapacity is reported in the state topic.
type LiveCapacity struct {
	AvailableVideoNumber  int `json:"available_video_number"`
	CoexistVideoNumberMax int `json:"coexist_video_number_max"`
	DeviceList            []struct {
		SN                    string `json:"sn"`
		AvailableVideoNumber  int    `json:"available_video_number"`
		CoexistVideoNumberMax int    `json:"coexist_video_number_max"`
		CameraList            []struct {
			CameraIndex           string `json:"camera_index"`
			AvailableVideoNumber  int    `json:"available_video_number"`
			CoexistVideoNumberMax int    `json:"coexist_video_number_max"`
			VideoList             []struct {
				VideoIndex           string   `json:"video_index"`
				VideoType            string   `json:"video_type"`
				SwitchableVideoTypes []string `json:"switchable_video_types"`
			} `json:"video_list"`
		} `json:"camera_list"`
	} `json:"device_list"`
}

// ServiceReply is data of a services_reply.
type ServiceReply struct {
	Result int             `json:"result"`
	Output json.RawMessage `json:"output,omitempty"`
	Info   json.RawMessage `json:"info,omitempty"`
}

// DockMethods are control services that only need an empty data body (or simple payload).
var DockMethods = map[string]string{
	"debug_mode_open":        "开启远程调试模式",
	"debug_mode_close":       "关闭远程调试模式",
	"cover_open":             "打开舱盖（需远程调试模式）",
	"cover_close":            "关闭舱盖（需远程调试模式）",
	"drone_open":             "飞行器开机（需远程调试模式）",
	"drone_close":            "飞行器关机（需远程调试模式）",
	"device_reboot":          "机场重启（需远程调试模式）",
	"charge_open":            "开启充电（需远程调试模式）",
	"charge_close":           "关闭充电（需远程调试模式）",
	"putter_open":            "推杆展开（需远程调试模式，Dock1）",
	"putter_close":           "推杆闭合（需远程调试模式，Dock1）",
	"supplement_light_open":  "打开补光灯（需远程调试模式）",
	"supplement_light_close": "关闭补光灯（需远程调试模式）",
	"drone_format":           "飞行器数据格式化（需远程调试模式）",
	"device_format":          "机场数据格式化（需远程调试模式）",
	"return_home":            "一键返航",
	"return_home_cancel":     "取消返航",
}

// ErrorText gives a human readable message for common Cloud API result codes.
func ErrorText(code int) string {
	switch code {
	case 0:
		return "成功"
	case 314000:
		return "设备当前无法支持该操作，建议检查设备当前工作状态"
	case 314001:
		return "下发的任务为空"
	case 316001, 316002:
		return "飞行器任务条件不满足"
	case 319001:
		return "当前任务无法执行，机场正处于作业中"
	case 319999:
		return "设备内部错误"
	case 321000:
		return "航线执行失败"
	case 514100:
		return "机场运行异常，请重启机场后重试"
	case 514114:
		return "飞行器不在舱内，无法执行该操作"
	case 513003:
		return "相机不存在或直播类型错误"
	case 513005:
		return "直播已在进行中"
	case 513010:
		return "直播失败，设备无法联网"
	case 513012:
		return "直播失败，设备在推流中"
	}
	return fmt.Sprintf("错误码 %d", code)
}
