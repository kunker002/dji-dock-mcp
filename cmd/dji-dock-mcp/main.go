// Command dji-dock-mcp runs the DJI Cloud API platform with admin console and MCP endpoint.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/kunker002/dji-dock-mcp/internal/api"
	"github.com/kunker002/dji-dock-mcp/internal/broker"
	"github.com/kunker002/dji-dock-mcp/internal/mcpserver"
	"github.com/kunker002/dji-dock-mcp/internal/oss"
	"github.com/kunker002/dji-dock-mcp/internal/service"
	"github.com/kunker002/dji-dock-mcp/internal/settings"
	"github.com/kunker002/dji-dock-mcp/internal/store"
	"github.com/kunker002/dji-dock-mcp/web"
)

var version = "dev"

func env(k, def string) string {
	if v, ok := os.LookupEnv(k); ok && v != "" {
		return v
	}
	return def
}

func main() {
	var (
		httpAddr     = flag.String("http", env("HTTP_ADDR", ":8080"), "HTTP listen address (admin UI, API, /mcp)")
		dataDir      = flag.String("data", env("DATA_DIR", "./data"), "data directory (SQLite DB, wayline files)")
		embedded     = flag.Bool("mqtt-embedded", env("MQTT_EMBEDDED", "true") == "true", "run the embedded MQTT broker")
		mqttAddr     = flag.String("mqtt-addr", env("MQTT_EMBEDDED_ADDR", ":1883"), "embedded broker TCP address")
		mqttWS       = flag.String("mqtt-ws-addr", env("MQTT_EMBEDDED_WS_ADDR", ""), "embedded broker WebSocket address (optional)")
		adminUser    = flag.String("admin-user", env("ADMIN_USERNAME", "admin"), "initial admin username")
		adminPass    = flag.String("admin-password", env("ADMIN_PASSWORD", ""), "initial admin password (random if empty)")
		resetAdmin   = flag.String("reset-admin-password", "", "reset the admin password and exit")
		logLevel     = flag.String("log-level", env("LOG_LEVEL", "info"), "debug|info|warn|error")
		printVersion = flag.Bool("version", false, "print version")
	)
	flag.Parse()
	if *printVersion {
		fmt.Println(version)
		return
	}

	var lvl slog.Level
	_ = lvl.UnmarshalText([]byte(*logLevel))
	log := slog.New(slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{Level: lvl}))

	st, err := store.Open(*dataDir)
	if err != nil {
		log.Error("open store", "err", err)
		os.Exit(1)
	}
	defer st.Close()

	if *resetAdmin != "" {
		if err := api.ResetAdminPassword(st, *resetAdmin); err != nil {
			log.Error("reset admin", "err", err)
			os.Exit(1)
		}
		fmt.Println("admin password reset")
		return
	}
	gen, err := api.EnsureAdmin(st, *adminUser, *adminPass)
	if err != nil {
		log.Error("init admin", "err", err)
		os.Exit(1)
	}
	if gen != "" {
		log.Warn("========================================================")
		log.Warn("admin account created", "username", *adminUser, "password", gen)
		log.Warn("please log in and change the password")
		log.Warn("========================================================")
	}

	sm, err := settings.NewManager(st)
	if err != nil {
		log.Error("load settings", "err", err)
		os.Exit(1)
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	info := map[string]any{"embedded_broker": *embedded, "data_dir": *dataDir}
	if *embedded {
		// Make sure the platform has its own credential on the embedded broker.
		// On first start, point the default broker at the embedded one with its own credential.
		_, _ = sm.Update(func(a *settings.All) {
			for i := range a.MQTT.Brokers {
				b := &a.MQTT.Brokers[i]
				if b.ID == "default" && b.Username == "" {
					b.Username = "platform"
					b.Password = fmt.Sprintf("%x", time.Now().UnixNano())
					b.BrokerURL = "tcp://127.0.0.1" + portOf(*mqttAddr)
				}
			}
		})
		creds := func() []broker.Credential {
			m := sm.Get().MQTT
			out := []broker.Credential{{Username: m.DeviceUsername, Password: m.DevicePassword}}
			for _, b := range m.Brokers {
				if b.Username != "" {
					out = append(out, broker.Credential{Username: b.Username, Password: b.Password})
				}
			}
			return out
		}
		if _, err := broker.Start(*mqttAddr, *mqttWS, creds, log); err != nil {
			log.Error("start embedded broker", "err", err)
			os.Exit(1)
		}
		info["embedded_broker_addr"] = *mqttAddr
		if *mqttWS != "" {
			info["embedded_broker_ws_addr"] = *mqttWS
		}
		log.Info("embedded MQTT broker listening", "tcp", *mqttAddr, "ws", *mqttWS)
	}

	svc := service.New(st, sm, oss.NewIssuer(), *dataDir, log)
	svc.Start(ctx)
	defer svc.Hub.Close()

	mcpSrv := mcpserver.New(svc, version)
	webFS := web.FS()
	if webFS == nil {
		log.Warn("admin UI not built (web/dist missing); run `make web` - API and MCP are still available")
	}
	srv := &http.Server{
		Addr:              *httpAddr,
		Handler:           api.New(svc, mcpSrv, webFS, version, info).Handler(),
		ReadHeaderTimeout: 10 * time.Second,
	}
	go func() {
		log.Info("HTTP listening", "addr", *httpAddr, "admin", "/", "mcp", "/mcp")
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Error("http server", "err", err)
			stop()
		}
	}()
	<-ctx.Done()
	sctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_ = srv.Shutdown(sctx)
}

func portOf(addr string) string {
	if i := strings.LastIndex(addr, ":"); i >= 0 {
		return addr[i:]
	}
	return ":1883"
}
