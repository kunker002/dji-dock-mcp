package geo

import (
	"context"
	"crypto/md5"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"
)

// Point carries both coordinate systems. Use WGS84 for DJI devices, GCJ02 for Amap maps.
type Point struct {
	Latitude      float64 `json:"latitude"`  // WGS-84
	Longitude     float64 `json:"longitude"` // WGS-84
	GCJ02Latitude float64 `json:"gcj02_latitude"`
	GCJ02Lng      float64 `json:"gcj02_longitude"`
}

// Place is a search / geocode result.
type Place struct {
	Name     string `json:"name"`
	Address  string `json:"address"`
	Province string `json:"province,omitempty"`
	City     string `json:"city,omitempty"`
	District string `json:"district,omitempty"`
	Type     string `json:"type,omitempty"`
	Level    string `json:"level,omitempty"`
	Point
	AmapURL string `json:"amap_url"`
}

// flexString decodes Amap fields that are either a string or an empty array.
type flexString string

func (f *flexString) UnmarshalJSON(b []byte) error {
	if len(b) > 0 && b[0] == '"' {
		var s string
		if err := json.Unmarshal(b, &s); err != nil {
			return err
		}
		*f = flexString(s)
		return nil
	}
	var arr []string
	if json.Unmarshal(b, &arr) == nil && len(arr) > 0 {
		*f = flexString(strings.Join(arr, ","))
		return nil
	}
	*f = ""
	return nil
}

type Client struct {
	Key, Secret string
	BaseURL     string
	HTTP        *http.Client
}

var ErrNoKey = errors.New("未配置高德 Web 服务 Key（后台 → 系统配置 → 高德地图）")

func NewClient(key, secret string) *Client {
	return &Client{Key: key, Secret: secret, BaseURL: "https://restapi.amap.com", HTTP: &http.Client{Timeout: 10 * time.Second}}
}

func pointFromGCJ(loc string) (Point, bool) {
	lngS, latS, ok := strings.Cut(loc, ",")
	if !ok {
		return Point{}, false
	}
	lng, err1 := strconv.ParseFloat(strings.TrimSpace(lngS), 64)
	lat, err2 := strconv.ParseFloat(strings.TrimSpace(latS), 64)
	if err1 != nil || err2 != nil {
		return Point{}, false
	}
	wLat, wLng := GCJ02ToWGS84(lat, lng)
	return Point{Latitude: round(wLat), Longitude: round(wLng), GCJ02Latitude: lat, GCJ02Lng: lng}, true
}

func round(v float64) float64 { return float64(int64(v*1e7+0.5*sign(v))) / 1e7 }
func sign(v float64) float64 {
	if v < 0 {
		return -1
	}
	return 1
}

func markerURL(p Point, name string) string {
	return fmt.Sprintf("https://uri.amap.com/marker?position=%f,%f&name=%s", p.GCJ02Lng, p.GCJ02Latitude, url.QueryEscape(name))
}

func (c *Client) get(ctx context.Context, path string, q url.Values, out any) error {
	if c.Key == "" {
		return ErrNoKey
	}
	q.Set("key", c.Key)
	q.Set("output", "JSON")
	if c.Secret != "" {
		// 数字签名: md5(按参数名排序的 k=v&... + 私钥)
		keys := make([]string, 0, len(q))
		for k := range q {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		parts := make([]string, 0, len(keys))
		for _, k := range keys {
			parts = append(parts, k+"="+q.Get(k))
		}
		sum := md5.Sum([]byte(strings.Join(parts, "&") + c.Secret))
		q.Set("sig", hex.EncodeToString(sum[:]))
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.BaseURL+path+"?"+q.Encode(), nil)
	if err != nil {
		return err
	}
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return fmt.Errorf("请求高德接口失败: %w", err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	var head struct {
		Status   string `json:"status"`
		Info     string `json:"info"`
		Infocode string `json:"infocode"`
	}
	if err := json.Unmarshal(body, &head); err != nil {
		return fmt.Errorf("高德接口返回无法解析 (HTTP %d)", resp.StatusCode)
	}
	if head.Status != "1" {
		return fmt.Errorf("高德接口错误: %s (%s)", head.Info, head.Infocode)
	}
	return json.Unmarshal(body, out)
}

// Search finds POIs by keyword (place/text).
func (c *Client) Search(ctx context.Context, keyword, city string, limit int) ([]Place, error) {
	if strings.TrimSpace(keyword) == "" {
		return nil, errors.New("请输入关键字")
	}
	if limit <= 0 || limit > 25 {
		limit = 10
	}
	q := url.Values{"keywords": {keyword}, "offset": {strconv.Itoa(limit)}, "page": {"1"}, "extensions": {"base"}}
	if city != "" {
		q.Set("city", city)
	}
	var r struct {
		Pois []struct {
			Name     flexString `json:"name"`
			Type     flexString `json:"type"`
			Address  flexString `json:"address"`
			Location flexString `json:"location"`
			Pname    flexString `json:"pname"`
			Cityname flexString `json:"cityname"`
			Adname   flexString `json:"adname"`
		} `json:"pois"`
	}
	if err := c.get(ctx, "/v3/place/text", q, &r); err != nil {
		return nil, err
	}
	out := []Place{}
	for _, p := range r.Pois {
		pt, ok := pointFromGCJ(string(p.Location))
		if !ok {
			continue
		}
		pl := Place{Name: string(p.Name), Address: string(p.Address), Province: string(p.Pname), City: string(p.Cityname),
			District: string(p.Adname), Type: string(p.Type), Point: pt}
		pl.AmapURL = markerURL(pt, pl.Name)
		out = append(out, pl)
	}
	return out, nil
}

// Geocode converts a structured address to coordinates (geocode/geo).
func (c *Client) Geocode(ctx context.Context, address, city string) ([]Place, error) {
	if strings.TrimSpace(address) == "" {
		return nil, errors.New("请输入地址")
	}
	q := url.Values{"address": {address}}
	if city != "" {
		q.Set("city", city)
	}
	var r struct {
		Geocodes []struct {
			FormattedAddress flexString `json:"formatted_address"`
			Province         flexString `json:"province"`
			City             flexString `json:"city"`
			District         flexString `json:"district"`
			Location         flexString `json:"location"`
			Level            flexString `json:"level"`
		} `json:"geocodes"`
	}
	if err := c.get(ctx, "/v3/geocode/geo", q, &r); err != nil {
		return nil, err
	}
	out := []Place{}
	for _, g := range r.Geocodes {
		pt, ok := pointFromGCJ(string(g.Location))
		if !ok {
			continue
		}
		pl := Place{Name: string(g.FormattedAddress), Address: string(g.FormattedAddress), Province: string(g.Province),
			City: string(g.City), District: string(g.District), Level: string(g.Level), Point: pt}
		pl.AmapURL = markerURL(pt, pl.Name)
		out = append(out, pl)
	}
	return out, nil
}

// Locate resolves a free-form place name: POI search first, then structured geocoding.
func (c *Client) Locate(ctx context.Context, name, city string) ([]Place, error) {
	res, err := c.Search(ctx, name, city, 5)
	if err == nil && len(res) > 0 {
		return res, nil
	}
	g, gerr := c.Geocode(ctx, name, city)
	if gerr != nil {
		if err != nil {
			return nil, err
		}
		return nil, gerr
	}
	return g, nil
}

// Reverse converts WGS-84 coordinates to an address (geocode/regeo).
func (c *Client) Reverse(ctx context.Context, lat, lng float64) (*Place, error) {
	gLat, gLng := WGS84ToGCJ02(lat, lng)
	q := url.Values{"location": {fmt.Sprintf("%.6f,%.6f", gLng, gLat)}, "extensions": {"base"}}
	var r struct {
		Regeocode struct {
			FormattedAddress flexString `json:"formatted_address"`
			AddressComponent struct {
				Province flexString `json:"province"`
				City     flexString `json:"city"`
				District flexString `json:"district"`
			} `json:"addressComponent"`
		} `json:"regeocode"`
	}
	if err := c.get(ctx, "/v3/geocode/regeo", q, &r); err != nil {
		return nil, err
	}
	pt := Point{Latitude: lat, Longitude: lng, GCJ02Latitude: round(gLat), GCJ02Lng: round(gLng)}
	pl := &Place{Name: string(r.Regeocode.FormattedAddress), Address: string(r.Regeocode.FormattedAddress),
		Province: string(r.Regeocode.AddressComponent.Province), City: string(r.Regeocode.AddressComponent.City),
		District: string(r.Regeocode.AddressComponent.District), Point: pt}
	pl.AmapURL = markerURL(pt, pl.Name)
	return pl, nil
}
