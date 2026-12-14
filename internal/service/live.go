package service

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/kunker002/dji-dock-mcp/internal/dji"
	"github.com/kunker002/dji-dock-mcp/internal/settings"
)

// LiveStream describes a stream started through this platform.
type LiveStream struct {
	VideoID   string            `json:"video_id"`
	GatewaySN string            `json:"gateway_sn"`
	SN        string            `json:"sn"`
	Camera    string            `json:"camera_index"`
	Video     string            `json:"video_index"`
	URLType   int               `json:"url_type"`
	PushURL   string            `json:"push_url"`
	PlayURLs  map[string]string `json:"play_urls"`
	Quality   int               `json:"video_quality"`
	StartedAt int64             `json:"started_at"`
}

// Camera describes a camera that can be streamed, as reported by live_capacity.
type Camera struct {
	SN          string            `json:"sn"`
	CameraIndex string            `json:"camera_index"`
	VideoIndex  []string          `json:"video_index"`
	PlayURLs    map[string]string `json:"play_urls"`
	Living      bool              `json:"living"`
}

var unsafeChars = regexp.MustCompile(`[^A-Za-z0-9_-]+`)

// StreamName is the default stream key: {sn}_{camera} with unsafe characters replaced.
func StreamName(sn, camera string) string {
	return unsafeChars.ReplaceAllString(sn+"_"+camera, "_")
}

func render(tpl, gateway, sn, camera, video string) string {
	if tpl == "" {
		return ""
	}
	r := strings.NewReplacer(
		"{sn}", sn, "{gateway}", gateway, "{camera}", camera, "{video}", video,
		"{stream}", StreamName(sn, camera),
	)
	return r.Replace(tpl)
}

// PlayURLs renders the configured play templates.
func PlayURLs(c settings.Live, gateway, sn, camera, video string) map[string]string {
	out := map[string]string{}
	for k, tpl := range map[string]string{"flv": c.PlayFLV, "hls": c.PlayHLS, "webrtc": c.PlayWebRTC, "rtmp": c.PlayRTMP} {
		if u := render(tpl, gateway, sn, camera, video); u != "" {
			out[k] = u
		}
	}
	return out
}

// PushURL renders the url field of live_start_push for the configured url_type.
func PushURL(c settings.Live, gateway, sn, camera, video string) (string, error) {
	switch c.URLType {
	case 3: // GB28181
		v := url.Values{}
		v.Set("serverIP", c.GBServerIP)
		v.Set("serverPort", c.GBServerPort)
		v.Set("serverID", c.GBServerID)
		v.Set("agentID", c.GBAgentID)
		v.Set("agentPassword", c.GBAgentPwd)
		v.Set("localPort", c.GBLocalPort)
		v.Set("channel", c.GBChannel)
		if c.GBServerIP == "" || c.GBAgentID == "" {
			return "", errors.New("GB28181 参数未配置完整")
		}
		// DJI expects the raw key=value&... form without URL escaping.
		parts := []string{}
		for _, k := range []string{"serverIP", "serverPort", "serverID", "agentID", "agentPassword", "localPort", "channel"} {
			parts = append(parts, k+"="+v.Get(k))
		}
		return strings.Join(parts, "&"), nil
	default:
		u := render(c.PushTemplate, gateway, sn, camera, video)
		if u == "" {
			return "", errors.New("推流地址模板未配置")
		}
		return u, nil
	}
}

// Cameras lists streamable cameras for a gateway (from live_capacity) and their play URLs.
func (s *Service) Cameras(sn string) ([]Camera, error) {
	gw, dev, err := s.gatewayOf(sn)
	if err != nil {
		return nil, err
	}
	sn = dev.SN
	cfg := s.Settings.Get().Live
	s.mu.RLock()
	_, cached := s.liveCaps[gw]
	s.mu.RUnlock()
	if !cached {
		var c dji.LiveCapacity
		if found, _ := s.St.GetSetting("live_capacity:"+gw, &c); found {
			s.mu.Lock()
			s.liveCaps[gw] = &c
			s.mu.Unlock()
		}
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := []Camera{}
	lc := s.liveCaps[gw]
	if lc == nil {
		return out, nil
	}
	for _, d := range lc.DeviceList {
		if sn != gw && d.SN != sn {
			continue
		}
		for _, c := range d.CameraList {
			cam := Camera{SN: d.SN, CameraIndex: c.CameraIndex}
			for _, v := range c.VideoList {
				cam.VideoIndex = append(cam.VideoIndex, v.VideoIndex)
			}
			video := "normal-0"
			if len(cam.VideoIndex) > 0 {
				video = cam.VideoIndex[0]
			}
			cam.PlayURLs = PlayURLs(cfg, gw, d.SN, c.CameraIndex, video)
			_, cam.Living = s.lives[d.SN+"/"+c.CameraIndex+"/"+video]
			out = append(out, cam)
		}
	}
	return out, nil
}

type StartLiveInput struct {
	SN          string `json:"sn"`
	CameraIndex string `json:"camera_index,omitempty"`
	VideoIndex  string `json:"video_index,omitempty"`
	Quality     *int   `json:"video_quality,omitempty"`
}

// StartLive asks a device to push a camera stream to the configured push address.
func (s *Service) StartLive(ctx context.Context, a Actor, in StartLiveInput) (*LiveStream, error) {
	gw, dev, err := s.gatewayOf(in.SN)
	if err != nil {
		return nil, err
	}
	in.SN = dev.SN
	camera, video := in.CameraIndex, in.VideoIndex
	if camera == "" {
		cams, _ := s.Cameras(in.SN)
		if len(cams) == 0 {
			return nil, fmt.Errorf("未获取到 %s 的可直播相机 (live_capacity)，请指定 camera_index", in.SN)
		}
		camera = cams[0].CameraIndex
		if video == "" && len(cams[0].VideoIndex) > 0 {
			video = cams[0].VideoIndex[0]
		}
	}
	if video == "" {
		video = "normal-0"
	}
	cfg := s.Settings.Get().Live
	push, err := PushURL(cfg, gw, in.SN, camera, video)
	if err != nil {
		return nil, err
	}
	q := cfg.VideoQuality
	if in.Quality != nil {
		q = *in.Quality
	}
	videoID := in.SN + "/" + camera + "/" + video
	data := map[string]any{"url_type": cfg.URLType, "url": push, "video_id": videoID, "video_quality": q}
	rep, err := s.CallService(ctx, a, gw, "live_start_push", data)
	if err != nil && (rep == nil || rep.Result != 513005) { // 513005: already living
		return nil, err
	}
	ls := &LiveStream{VideoID: videoID, GatewaySN: gw, SN: in.SN, Camera: camera, Video: video, URLType: cfg.URLType,
		PushURL: push, PlayURLs: PlayURLs(cfg, gw, in.SN, camera, video), Quality: q, StartedAt: time.Now().UnixMilli()}
	s.mu.Lock()
	s.lives[videoID] = ls
	s.mu.Unlock()
	return ls, nil
}

func (s *Service) resolveVideoID(sn, camera, video string) (string, string, error) {
	if strings.Count(sn, "/") == 2 { // caller passed a full video_id
		parts := strings.SplitN(sn, "/", 2)
		gw, _, err := s.gatewayOf(parts[0])
		return gw, sn, err
	}
	gw, dev, err := s.gatewayOf(sn)
	if err != nil {
		return "", "", err
	}
	sn = dev.SN
	if camera == "" {
		s.mu.RLock()
		for id, l := range s.lives {
			if l.SN == sn {
				camera, video = l.Camera, l.Video
				_ = id
				break
			}
		}
		s.mu.RUnlock()
		if camera == "" {
			return "", "", errors.New("请指定 camera_index")
		}
	}
	if video == "" {
		video = "normal-0"
	}
	return gw, sn + "/" + camera + "/" + video, nil
}

func (s *Service) StopLive(ctx context.Context, a Actor, sn, camera, video string) error {
	gw, vid, err := s.resolveVideoID(sn, camera, video)
	if err != nil {
		return err
	}
	_, err = s.CallService(ctx, a, gw, "live_stop_push", map[string]any{"video_id": vid})
	s.mu.Lock()
	delete(s.lives, vid)
	s.mu.Unlock()
	return err
}

func (s *Service) SetLiveQuality(ctx context.Context, a Actor, sn, camera, video string, quality int) error {
	gw, vid, err := s.resolveVideoID(sn, camera, video)
	if err != nil {
		return err
	}
	_, err = s.CallService(ctx, a, gw, "live_set_quality", map[string]any{"video_id": vid, "video_quality": quality})
	if err == nil {
		s.mu.Lock()
		if l := s.lives[vid]; l != nil {
			l.Quality = quality
		}
		s.mu.Unlock()
	}
	return err
}

func (s *Service) SwitchLens(ctx context.Context, a Actor, sn, camera, video, lens string) error {
	gw, vid, err := s.resolveVideoID(sn, camera, video)
	if err != nil {
		return err
	}
	_, err = s.CallService(ctx, a, gw, "live_lens_change", map[string]any{"video_id": vid, "video_type": lens})
	return err
}

// Lives lists streams started through this platform.
func (s *Service) Lives() []*LiveStream {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]*LiveStream, 0, len(s.lives))
	for _, l := range s.lives {
		out = append(out, l)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].StartedAt > out[j].StartedAt })
	return out
}
