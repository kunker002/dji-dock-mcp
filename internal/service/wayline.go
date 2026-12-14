package service

import (
	"context"
	"crypto/md5"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/kunker002/dji-dock-mcp/internal/dji"
	"github.com/kunker002/dji-dock-mcp/internal/store"
)

// SaveWayline stores a KMZ wayline file.
func (s *Service) SaveWayline(name, fileName, remark string, r io.Reader) (*store.Wayline, error) {
	id := uuid.NewString()
	path := filepath.Join(s.WaylineDir(), id+".kmz")
	f, err := os.Create(path)
	if err != nil {
		return nil, err
	}
	h := md5.New()
	n, err := io.Copy(io.MultiWriter(f, h), io.LimitReader(r, 200<<20))
	f.Close()
	if err != nil {
		os.Remove(path)
		return nil, err
	}
	if n < 4 {
		os.Remove(path)
		return nil, errors.New("文件为空")
	}
	if name == "" {
		name = strings.TrimSuffix(fileName, filepath.Ext(fileName))
	}
	w := &store.Wayline{ID: id, Name: name, FileName: fileName, Fingerprint: hex.EncodeToString(h.Sum(nil)), Size: n, Remark: remark}
	if err := s.St.CreateWayline(w); err != nil {
		os.Remove(path)
		return nil, err
	}
	return w, nil
}

func (s *Service) DeleteWayline(id string) error {
	if err := s.St.DeleteWayline(id); err != nil {
		return err
	}
	_ = os.Remove(filepath.Join(s.WaylineDir(), id+".kmz"))
	return nil
}

// WaylineURL is the download URL handed to docks.
func (s *Service) WaylineURL(id string) string {
	base := strings.TrimRight(s.Settings.Get().Platform.PublicBaseURL, "/")
	return base + "/files/waylines/" + id + ".kmz"
}

func (s *Service) flightTaskFile(flightID string) (map[string]any, error) {
	t, err := s.St.GetFlightTask(flightID)
	if err != nil {
		return nil, err
	}
	w, err := s.St.GetWayline(t.WaylineID)
	if err != nil {
		return nil, err
	}
	return map[string]any{"url": s.WaylineURL(w.ID), "fingerprint": w.Fingerprint}, nil
}

type CreateTaskInput struct {
	DockSN               string `json:"dock_sn"`
	WaylineID            string `json:"wayline_id"`
	Name                 string `json:"name,omitempty"`
	TaskType             int    `json:"task_type,omitempty"`    // 0 immediate, 1 timed
	ExecuteTime          int64  `json:"execute_time,omitempty"` // unix ms, for timed tasks
	RthAltitude          int    `json:"rth_altitude,omitempty"` // 20-500 m
	OutOfControlAction   *int   `json:"out_of_control_action,omitempty"`
	RthMode              *int   `json:"rth_mode,omitempty"`
	WaylinePrecisionType *int   `json:"wayline_precision_type,omitempty"`
}

// CreateFlightTask sends flighttask_prepare and, for immediate tasks, flighttask_execute.
func (s *Service) CreateFlightTask(ctx context.Context, a Actor, in CreateTaskInput) (*store.FlightTask, error) {
	dock, err := s.St.FindDevice(in.DockSN)
	if err != nil {
		return nil, ErrDeviceNotFound
	}
	in.DockSN = dock.SN
	if dock.Domain != dji.DomainDock {
		return nil, fmt.Errorf("%s 不是机场设备", in.DockSN)
	}
	w, err := s.St.GetWayline(in.WaylineID)
	if err != nil {
		return nil, errors.New("航线不存在")
	}
	p, err := s.GetDockParams(dock.SN)
	if err != nil {
		return nil, err
	}
	if in.RthAltitude == 0 {
		in.RthAltitude = int(p.RthAltitude)
	}
	if in.RthAltitude < 20 || in.RthAltitude > 1500 {
		return nil, errors.New("rth_altitude 需在 20~1500 米之间")
	}
	if in.OutOfControlAction == nil {
		v := p.OutOfControlAction
		in.OutOfControlAction = &v
	}
	if in.RthMode == nil {
		v := p.RthMode
		in.RthMode = &v
	}
	if in.WaylinePrecisionType == nil && p.WaylinePrecisionType >= 0 {
		v := p.WaylinePrecisionType
		in.WaylinePrecisionType = &v
	}
	if in.TaskType == 0 {
		if err := s.preflight(dock.SN, p); err != nil {
			return nil, err
		}
	}
	now := time.Now().UnixMilli()
	switch in.TaskType {
	case 0:
		in.ExecuteTime = now
	case 1:
		if in.ExecuteTime <= now {
			return nil, errors.New("定时任务的 execute_time 必须晚于当前时间 (毫秒时间戳)")
		}
	default:
		return nil, errors.New("task_type 仅支持 0(立即) 或 1(定时)")
	}
	t := &store.FlightTask{
		FlightID: uuid.NewString(), Name: in.Name, DockSN: in.DockSN, WaylineID: w.ID, TaskType: in.TaskType,
		ExecuteTime: in.ExecuteTime, RthAltitude: in.RthAltitude, OutOfControlAction: *in.OutOfControlAction, Status: "created",
	}
	if t.Name == "" {
		t.Name = w.Name + " " + time.UnixMilli(in.ExecuteTime).Format("01-02 15:04")
	}
	if err := s.St.CreateFlightTask(t); err != nil {
		return nil, err
	}
	data := map[string]any{
		"flight_id":                 t.FlightID,
		"execute_time":              t.ExecuteTime,
		"task_type":                 t.TaskType,
		"wayline_type":              0,
		"file":                      map[string]any{"url": s.WaylineURL(w.ID), "fingerprint": w.Fingerprint},
		"rth_altitude":              t.RthAltitude,
		"out_of_control_action":     t.OutOfControlAction,
		"exit_wayline_when_rc_lost": p.ExitWaylineWhenRcLost,
	}
	if in.RthMode != nil {
		data["rth_mode"] = *in.RthMode
	}
	if in.WaylinePrecisionType != nil {
		data["wayline_precision_type"] = *in.WaylinePrecisionType
	}
	if _, err := s.CallService(ctx, a, in.DockSN, "flighttask_prepare", data); err != nil {
		_ = s.St.UpdateFlightTaskStatus(t.FlightID, "failed", "prepare: "+err.Error(), 0, 0)
		t.Status, t.Message = "failed", err.Error()
		return t, err
	}
	_ = s.St.UpdateFlightTaskStatus(t.FlightID, "prepared", "", 0, 0)
	t.Status = "prepared"
	if t.TaskType == 0 {
		if err := s.executeFlightTask(ctx, a, t.FlightID); err != nil {
			t.Status, t.Message = "failed", err.Error()
			return t, err
		}
		t.Status = "sent"
	} else {
		s.scheduleTask(t)
	}
	return t, nil
}

func (s *Service) executeFlightTask(ctx context.Context, a Actor, flightID string) error {
	t, err := s.St.GetFlightTask(flightID)
	if err != nil {
		return err
	}
	if t.Status != "prepared" {
		return nil
	}
	if _, err := s.CallService(ctx, a, t.DockSN, "flighttask_execute", map[string]any{"flight_id": flightID}); err != nil {
		_ = s.St.UpdateFlightTaskStatus(flightID, "failed", "execute: "+err.Error(), 0, 0)
		return err
	}
	_ = s.St.UpdateFlightTaskStatus(flightID, "sent", "", 0, 0)
	return nil
}

func (s *Service) scheduleTask(t *store.FlightTask) {
	d := time.Until(time.UnixMilli(t.ExecuteTime))
	if d < 0 {
		d = 0
	}
	s.timersMu.Lock()
	defer s.timersMu.Unlock()
	if old := s.timers[t.FlightID]; old != nil {
		old.Stop()
	}
	id := t.FlightID
	s.timers[id] = time.AfterFunc(d, func() {
		s.timersMu.Lock()
		delete(s.timers, id)
		s.timersMu.Unlock()
		ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
		defer cancel()
		if err := s.executeFlightTask(ctx, Actor{Source: "system", Name: "scheduler"}, id); err != nil {
			s.Log.Error("timed task execute failed", "flight_id", id, "err", err)
		}
	})
}

func (s *Service) restoreTimers() {
	tasks, err := s.St.PendingTimedTasks()
	if err != nil {
		return
	}
	for _, t := range tasks {
		if time.Since(time.UnixMilli(t.ExecuteTime)) > 10*time.Minute {
			_ = s.St.UpdateFlightTaskStatus(t.FlightID, "expired", "服务重启时任务已过期", 0, 0)
			continue
		}
		s.scheduleTask(t)
	}
}

// FlightControl sends pause / recovery / undo / return_home / return_home_cancel.
func (s *Service) FlightControl(ctx context.Context, a Actor, dockSN, action string, flightIDs []string) error {
	var data any = map[string]any{}
	switch action {
	case "pause", "recovery":
		action = "flighttask_" + action
	case "undo":
		if len(flightIDs) == 0 {
			return errors.New("undo 需要 flight_ids")
		}
		action = "flighttask_undo"
		data = map[string]any{"flight_ids": flightIDs}
		s.timersMu.Lock()
		for _, id := range flightIDs {
			if t := s.timers[id]; t != nil {
				t.Stop()
				delete(s.timers, id)
			}
		}
		s.timersMu.Unlock()
	case "return_home", "return_home_cancel":
	default:
		return fmt.Errorf("不支持的动作 %s", action)
	}
	_, err := s.CallService(ctx, a, dockSN, action, data)
	if err == nil && action == "flighttask_undo" {
		for _, id := range flightIDs {
			_ = s.St.UpdateFlightTaskStatus(id, "canceled", "", 0, 0)
		}
	}
	return err
}

// DockControl sends a remote-debug / dock control service.
func (s *Service) DockControl(ctx context.Context, a Actor, dockSN, method string, data map[string]any) (*dji.ServiceReply, error) {
	if _, ok := dji.DockMethods[method]; !ok {
		return nil, fmt.Errorf("不支持的机场控制指令 %s", method)
	}
	gw, _, err := s.gatewayOf(dockSN)
	if err != nil {
		return nil, err
	}
	return s.CallService(ctx, a, gw, method, data)
}

// MediaWithURL lists media files with public URLs.
func (s *Service) MediaWithURL(gatewaySN, flightID string, limit int) ([]*store.MediaFile, error) {
	list, err := s.St.ListMedia(gatewaySN, flightID, limit)
	if err != nil {
		return nil, err
	}
	o := s.Settings.Get().OSS
	for _, m := range list {
		if o.PublicURL != "" {
			m.URL = strings.TrimRight(o.PublicURL, "/") + "/" + strings.TrimLeft(m.ObjectKey, "/")
		}
	}
	return list, nil
}
