//go:build windows

package protect

import (
	"context"
	"fmt"
	"net"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"time"
)

var (
	sessionMu       sync.Mutex
	sessionGateways []string
)

// RegisterTunnelSessionGateway records the IPv4 gateway installed for this VPN
// session (TUN Addr().Next()). Used to remove only our routes on stop/cleanup.
func RegisterTunnelSessionGateway(gateway string) {
	gw := strings.TrimSpace(gateway)
	if gw == "" {
		return
	}
	sessionMu.Lock()
	defer sessionMu.Unlock()
	for _, existing := range sessionGateways {
		if existing == gw {
			return
		}
	}
	sessionGateways = append(sessionGateways, gw)
}

// ClearSessionTunnelRoutes removes default routes recorded for the active or
// last StreamPass session. Best-effort; may require Administrator.
func ClearSessionTunnelRoutes() error {
	sessionMu.Lock()
	gws := append([]string(nil), sessionGateways...)
	sessionGateways = nil
	sessionMu.Unlock()

	var lastErr error
	for _, gw := range gws {
		if err := deleteDefaultRouteViaGateway(gw); err != nil {
			lastErr = err
		}
	}
	return lastErr
}

// A crash can discard the session record. Recover only the route on our
// named Wintun adapter, matching its current index and tunnel next hop.
func clearStaleTunnelDefaultRouteImpl() error {
	if err := ClearSessionTunnelRoutes(); err != nil {
		return err
	}
	return deleteDefaultRouteViaGateway("10.10.0.2")
}

func deleteDefaultRouteViaGateway(gateway string) error {
	ip := net.ParseIP(gateway)
	if ip == nil || ip.To4() == nil {
		return fmt.Errorf("invalid tunnel gateway %q", gateway)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	script := fmt.Sprintf(`$ErrorActionPreference='Stop'
 $nic = Get-NetAdapter -IncludeHidden | Where-Object { $_.Name -eq 'StreamPass' -and ([guid]$_.InterfaceGuid) -eq [guid]'f433e74a-97bd-32cd-9dcc-f7d252cf530a' }
 foreach ($n in $nic) {
 Get-NetRoute -InterfaceIndex $n.ifIndex -AddressFamily IPv4 -PolicyStore ActiveStore | Where-Object { $_.DestinationPrefix -eq '0.0.0.0/0' -and $_.NextHop -eq '%s' } | Remove-NetRoute -Confirm:$false
 }`, ip.String())
	out, err := exec.CommandContext(ctx, "powershell", "-NoProfile", "-NonInteractive", "-Command", script).CombinedOutput()
	if err != nil {
		return fmt.Errorf("clean StreamPass route: %w (%s)", err, strings.TrimSpace(string(out)))
	}
	return nil
}

// defaultRouteInterfaceIndex returns the Windows default-route NIC before TUN.
func defaultRouteInterfaceIndex() (index int, name string, ok bool) {
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, "powershell", "-NoProfile", "-NonInteractive", "-Command",
		`$r = Get-NetRoute -DestinationPrefix '0.0.0.0/0' -ErrorAction SilentlyContinue | Sort-Object RouteMetric | Select-Object -First 1; if (-not $r) { exit 1 }; $alias = (Get-NetIPInterface -InterfaceIndex $r.InterfaceIndex -AddressFamily IPv4 -ErrorAction SilentlyContinue).InterfaceAlias; Write-Output ("{0}|{1}" -f $r.InterfaceIndex, $alias)`,
	).CombinedOutput()
	if err != nil {
		return 0, "", false
	}
	parts := strings.Split(strings.TrimSpace(string(out)), "|")
	if len(parts) < 2 {
		return 0, "", false
	}
	idx, err := strconv.Atoi(strings.TrimSpace(parts[0]))
	if err != nil || idx <= 0 {
		return 0, "", false
	}
	name = strings.TrimSpace(parts[1])
	if name == "" {
		iface, err := net.InterfaceByIndex(idx)
		if err != nil {
			return 0, "", false
		}
		name = iface.Name
	}
	if IsTunnelInterface(name) {
		return 0, "", false
	}
	return idx, name, true
}
