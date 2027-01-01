package config

import (
	"errors"
	"net/netip"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"
)

type Config struct {
	Addr            string
	ShutdownTimeout time.Duration
	ProviderOrigin  string
	ProviderKeyEnv  string
}

func Load() (Config, error) {
	cfg := Config{
		Addr:            "127.0.0.1:8080",
		ShutdownTimeout: 8 * time.Second, // Leave time to exit within a 10-second container grace period.
	}
	if addr := os.Getenv("GATEWAY_ADDR"); addr != "" {
		cfg.Addr = addr
	}
	if value := os.Getenv("SHUTDOWN_TIMEOUT"); value != "" {
		timeout, err := time.ParseDuration(value)
		if err != nil || timeout <= 0 {
			return Config{}, errors.New("SHUTDOWN_TIMEOUT must be a positive duration")
		}
		cfg.ShutdownTimeout = timeout
	}
	cfg.ProviderOrigin = os.Getenv("GATEWAY_PROVIDER_ORIGIN")
	if cfg.ProviderOrigin == "" {
		return Config{}, errors.New("GATEWAY_PROVIDER_ORIGIN is required")
	}
	if !isHTTPOrigin(cfg.ProviderOrigin) {
		return Config{}, errors.New("GATEWAY_PROVIDER_ORIGIN must be an HTTP or HTTPS origin")
	}
	cfg.ProviderKeyEnv = os.Getenv("GATEWAY_PROVIDER_KEY_ENV")
	if cfg.ProviderKeyEnv != "" && os.Getenv(cfg.ProviderKeyEnv) == "" {
		return Config{}, errors.New("GATEWAY_PROVIDER_KEY_ENV must name a nonempty environment variable")
	}
	return cfg, nil
}

func isHTTPOrigin(value string) bool {
	u, err := url.Parse(value)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.User != nil || !validOriginHost(u) {
		return false
	}
	path := u.EscapedPath()
	if (path != "" && path != "/") || u.ForceQuery || u.RawQuery != "" || strings.Contains(value, "#") {
		return false
	}
	if port := u.Port(); port != "" {
		n, err := strconv.ParseUint(port, 10, 16)
		return err == nil && n != 0
	}
	return !strings.HasSuffix(u.Host, ":")
}

func validOriginHost(u *url.URL) bool {
	host := u.Hostname()
	if host == "" || strings.ContainsAny(host, "[]<>\"`{}^|\\") {
		return false
	}
	if strings.HasPrefix(u.Host, "[") {
		ip, err := netip.ParseAddr(host)
		return err == nil && ip.Is6()
	}
	return !strings.Contains(host, ":")
}
