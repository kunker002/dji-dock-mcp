package geo

import (
	"context"
	"math"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestRoundTrip(t *testing.T) {
	lat, lng := 22.5431, 114.0579 // Shenzhen
	gLat, gLng := WGS84ToGCJ02(lat, lng)
	if math.Abs(gLat-lat) < 1e-4 {
		t.Fatal("expected an offset inside China")
	}
	wLat, wLng := GCJ02ToWGS84(gLat, gLng)
	if math.Abs(wLat-lat) > 1e-7 || math.Abs(wLng-lng) > 1e-7 {
		t.Fatalf("round trip %f,%f", wLat, wLng)
	}
	if a, b := WGS84ToGCJ02(48.85, 2.35); a != 48.85 || b != 2.35 {
		t.Fatal("outside China should be unchanged")
	}
}

func TestSearchParsesAmap(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("key") != "k" || r.URL.Query().Get("sig") == "" {
			t.Errorf("missing key/sig: %s", r.URL.RawQuery)
		}
		switch r.URL.Path {
		case "/v3/place/text":
			w.Write([]byte(`{"status":"1","info":"OK","infocode":"10000","pois":[{"name":"深圳湾公园","type":"风景名胜","address":[],"location":"113.947,22.509","pname":"广东省","cityname":"深圳市","adname":"南山区"}]}`))
		case "/v3/geocode/regeo":
			w.Write([]byte(`{"status":"1","info":"OK","infocode":"10000","regeocode":{"formatted_address":"广东省深圳市南山区","addressComponent":{"province":"广东省","city":[],"district":"南山区"}}}`))
		default:
			w.Write([]byte(`{"status":"0","info":"INVALID_USER_KEY","infocode":"10001"}`))
		}
	}))
	defer srv.Close()
	c := NewClient("k", "secret")
	c.BaseURL = srv.URL
	res, err := c.Search(context.Background(), "深圳湾公园", "", 5)
	if err != nil || len(res) != 1 || res[0].Address != "" || res[0].GCJ02Lng != 113.947 || res[0].Longitude >= 113.947 {
		t.Fatalf("%+v %v", res, err)
	}
	p, err := c.Reverse(context.Background(), 22.51, 113.94)
	if err != nil || p.Address != "广东省深圳市南山区" || p.City != "" {
		t.Fatalf("%+v %v", p, err)
	}
	if _, err := c.Geocode(context.Background(), "x", ""); err == nil {
		t.Fatal("expected error")
	}
}
