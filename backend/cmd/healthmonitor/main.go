// Command healthmonitor probes Hysteria TLS and authentication from the
// monitoring host, then publishes each relay's health and handshake latency.
package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"time"

	"streampass/backend/internal/infrastructure/hysteria"
)

type serverDTO struct {
	ID               string  `json:"id"`
	ConnectionConfig string  `json:"connection_config"`
	LoadRatio        float64 `json:"load_ratio"`
}

type healthCheckRequest struct {
	ID        string  `json:"id"`
	Healthy   bool    `json:"healthy"`
	LoadRatio float64 `json:"load_ratio"`
	RTTMillis int     `json:"rtt_ms"`
}

type config struct {
	backendURL    string
	adminKey      string
	checkInterval time.Duration
	checkTimeout  time.Duration
	probeBinary   string
	probeAuth     string
	stats         *hysteria.Sessions
	statsRelayID  string
	maxSessions   int
}

func main() {
	log := slog.New(slog.NewJSONHandler(os.Stdout, nil)).With(slog.String("module", "healthmonitor"))
	cfg, err := loadConfig()
	if err != nil {
		log.Error("invalid configuration", slog.String("error", err.Error()))
		os.Exit(1)
	}
	client := &http.Client{Timeout: cfg.checkTimeout + 5*time.Second}
	log.Info("health monitor starting", slog.Duration("check_interval", cfg.checkInterval), slog.Duration("check_timeout", cfg.checkTimeout))

	ticker := time.NewTicker(cfg.checkInterval)
	defer ticker.Stop()
	runOnce(client, cfg, log)
	for range ticker.C {
		runOnce(client, cfg, log)
	}
}

func loadConfig() (config, error) {
	cfg := config{
		backendURL:    strings.TrimRight(os.Getenv("BACKEND_URL"), "/"),
		adminKey:      os.Getenv("ADMIN_API_KEY"),
		checkInterval: envDurationOr("CHECK_INTERVAL", 60*time.Second),
		checkTimeout:  envDurationOr("CHECK_TIMEOUT", 5*time.Second),
		probeBinary:   "/relay-probe",
		probeAuth:     os.Getenv("HEALTH_RELAY_AUTH"),
	}
	if cfg.backendURL == "" || cfg.adminKey == "" {
		return config{}, fmt.Errorf("BACKEND_URL and ADMIN_API_KEY must be set")
	}
	if path := os.Getenv("HEALTH_RELAY_PROBE_BINARY"); path != "" {
		cfg.probeBinary = path
	}
	if limit := os.Getenv("HEALTH_MAX_RELAY_SESSIONS"); limit != "" {
		maxSessions, err := strconv.Atoi(limit)
		cfg.statsRelayID = os.Getenv("HEALTH_STATS_RELAY_ID")
		if err != nil || maxSessions <= 0 || cfg.statsRelayID == "" {
			return config{}, fmt.Errorf("health load requires a positive capacity and a relay ID")
		}
		cfg.maxSessions = maxSessions
		cfg.stats, err = hysteria.NewSessions(os.Getenv("RELAY_STATS_URL"), os.Getenv("RELAY_STATS_SECRET"), nil)
		if err != nil {
			return config{}, err
		}
	}
	return cfg, nil
}

func envDurationOr(key string, fallback time.Duration) time.Duration {
	duration, err := time.ParseDuration(os.Getenv(key))
	if err != nil || duration <= 0 {
		return fallback
	}
	return duration
}

func runOnce(client *http.Client, cfg config, log *slog.Logger) {
	servers, err := fetchServers(client, cfg)
	if err != nil {
		log.Error("failed to fetch server list", slog.String("error", err.Error()))
		return
	}
	for _, srv := range servers {
		healthy, rttMillis := probeHysteria(srv.ConnectionConfig, cfg)
		loadRatio := srv.LoadRatio
		if cfg.stats != nil && srv.ID == cfg.statsRelayID {
			ctx, cancel := context.WithTimeout(context.Background(), cfg.checkTimeout)
			count, err := cfg.stats.OnlineCount(ctx)
			cancel()
			if err == nil {
				loadRatio = min(1, float64(count)/float64(cfg.maxSessions))
			} else {
				log.Warn("relay load check failed", slog.String("server_id", srv.ID))
			}
		}
		result := healthCheckRequest{ID: srv.ID, Healthy: healthy, RTTMillis: rttMillis, LoadRatio: loadRatio}
		if err := reportHealth(client, cfg, result); err != nil {
			log.Error("failed to report health", slog.String("server_id", srv.ID), slog.String("error", err.Error()))
			continue
		}
		log.Info("checked server", slog.String("server_id", srv.ID), slog.Bool("healthy", healthy), slog.Int("rtt_ms", rttMillis))
	}
}

func fetchServers(client *http.Client, cfg config) ([]serverDTO, error) {
	req, err := http.NewRequest(http.MethodGet, cfg.backendURL+"/api/v1/servers/all", nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("X-Admin-Key", cfg.adminKey)
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("unexpected status %d from GET /servers/all", resp.StatusCode)
	}
	var servers []serverDTO
	if err := json.NewDecoder(resp.Body).Decode(&servers); err != nil {
		return nil, fmt.Errorf("failed to decode server list: %w", err)
	}
	return servers, nil
}

func probeHysteria(connectionConfig string, cfg config) (bool, int) {
	if connectionConfig == "" {
		return false, 0
	}
	payload, err := json.Marshal(map[string]string{
		"connection_config": connectionConfig, "auth": cfg.probeAuth,
	})
	if err != nil {
		return false, 0
	}
	ctx, cancel := context.WithTimeout(context.Background(), cfg.checkTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, cfg.probeBinary)
	cmd.Stdin = bytes.NewReader(payload)
	result, err := cmd.Output()
	if err != nil {
		return false, 0
	}
	rtt, err := strconv.Atoi(strings.TrimSpace(string(result)))
	if err != nil || rtt < 1 {
		return false, 0
	}
	return true, rtt
}

func reportHealth(client *http.Client, cfg config, result healthCheckRequest) error {
	body, err := json.Marshal(result)
	if err != nil {
		return err
	}
	req, err := http.NewRequest(http.MethodPost, cfg.backendURL+"/api/v1/servers/health", bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Admin-Key", cfg.adminKey)
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusNoContent {
		return fmt.Errorf("unexpected status %d from POST /servers/health", resp.StatusCode)
	}
	return nil
}
