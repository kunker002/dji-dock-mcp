package service

import (
	"context"
	"errors"

	"github.com/kunker002/dji-dock-mcp/internal/geo"
)

// Geo returns an Amap client using the current settings.
func (s *Service) Geo() *geo.Client {
	m := s.Settings.Get().Map
	return geo.NewClient(m.AmapKey, m.AmapSecret)
}

func (s *Service) city(c string) string {
	if c != "" {
		return c
	}
	return s.Settings.Get().Map.DefaultCity
}

func (s *Service) SearchPlace(ctx context.Context, keyword, city string, limit int) ([]geo.Place, error) {
	return s.Geo().Search(ctx, keyword, s.city(city), limit)
}

func (s *Service) Geocode(ctx context.Context, address, city string) ([]geo.Place, error) {
	return s.Geo().Geocode(ctx, address, s.city(city))
}

func (s *Service) ReverseGeocode(ctx context.Context, lat, lng float64) (*geo.Place, error) {
	return s.Geo().Reverse(ctx, lat, lng)
}

// LocatePlace resolves a place name to the best matching WGS-84 point.
func (s *Service) LocatePlace(ctx context.Context, name, city string) (*geo.Place, error) {
	res, err := s.Geo().Locate(ctx, name, s.city(city))
	if err != nil {
		return nil, err
	}
	if len(res) == 0 {
		return nil, errors.New("未找到地点: " + name)
	}
	return &res[0], nil
}
