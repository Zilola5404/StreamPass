// Command relay-probe checks the same Hysteria handshake used by the apps.
package main

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"time"

	"github.com/apernet/hysteria/core/v2/client"
	"streampass/go_core/internal/hyconfig"
)

func main() {
	var request struct {
		ConnectionConfig string `json:"connection_config"`
		Auth             string `json:"auth"`
	}
	if err := json.NewDecoder(io.LimitReader(os.Stdin, 4096)).Decode(&request); err != nil {
		os.Exit(1)
	}
	cfg, _, err := hyconfig.BuildClientConfig(request.ConnectionConfig, "", 0)
	if err != nil {
		os.Exit(1)
	}
	if request.Auth != "" {
		cfg.Auth = request.Auth
	}
	if cfg.Auth == "" {
		os.Exit(1)
	}
	start := time.Now()
	relay, _, err := client.NewClient(cfg)
	if err != nil {
		os.Exit(1)
	}
	defer relay.Close()
	fmt.Println(max(1, time.Since(start).Milliseconds()))
}
