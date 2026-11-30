package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"time"
)

var errNoTailscale = errors.New("Tailscale is not installed — get it from https://tailscale.com/download , log in, then try again")

func findTailscale() string {
	if p, err := exec.LookPath("tailscale"); err == nil {
		return p
	}
	for _, p := range []string{
		`C:\Program Files\Tailscale\tailscale.exe`,
		`C:\Program Files (x86)\Tailscale\tailscale.exe`,
		"/Applications/Tailscale.app/Contents/MacOS/Tailscale",
	} {
		if _, err := os.Stat(p); err == nil {
			return p
		}
	}
	return ""
}

// tailscaleHost returns this PC's Tailscale name, e.g. "my-pc.tail1234.ts.net".
func tailscaleHost(ts string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, ts, "status", "--json").Output()
	if err != nil && len(out) == 0 {
		return "", fmt.Errorf("could not ask Tailscale for its status: %w", err)
	}
	var st struct {
		BackendState string
		Self         struct{ DNSName string }
	}
	if err := json.Unmarshal(out, &st); err != nil {
		return "", fmt.Errorf("could not read Tailscale status: %w", err)
	}
	if st.BackendState != "Running" {
		return "", fmt.Errorf("Tailscale is installed but not connected (state: %s). Open Tailscale from the system tray and log in", st.BackendState)
	}
	host := strings.TrimSuffix(st.Self.DNSName, ".")
	if host == "" {
		return "", errors.New("Tailscale has no name for this PC yet; make sure MagicDNS is on in the Tailscale admin page")
	}
	return host, nil
}

// startFunnel makes https://<host>/ forward to kuku on this PC. The setting is
// remembered by Tailscale, so this is quick after the first time. The first time,
// Tailscale may print a link to approve Funnel — the output is shown to the user.
func startFunnel(ts string, port int) error {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, ts, "funnel", "--bg", strconv.Itoa(port))
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stdout
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("turning on Tailscale Funnel failed: %w", err)
	}
	return nil
}

// setupPublicURL returns the address ChatGPT should use (without the secret path).
func setupPublicURL(port int) (string, error) {
	ts := findTailscale()
	if ts == "" {
		return "", errNoTailscale
	}
	host, err := tailscaleHost(ts)
	if err != nil {
		return "", err
	}
	if err := startFunnel(ts, port); err != nil {
		return "", err
	}
	return "https://" + host, nil
}
