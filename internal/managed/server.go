package managed

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"time"

	"github.com/BI8SYN/rf-link-server-beacon/internal/app"
	"github.com/BI8SYN/rf-link-server-beacon/internal/config"
)

type stackConfig struct {
	data, exchange, password, settings string
	mqtt, auth, broker, sasURL         string
	boot, loaded, sasRoots, sasListen  string
	passwordGroup                      int
}

var composeStack = stackConfig{
	data: "/data", exchange: "/exchange", password: "/dashboard/password",
	mqtt: ":1883", auth: ":8081", broker: "emqx:1883", sasURL: "http://sas:8080",
	boot: "/brokerdata/beacon-boot", loaded: "/sasdata/beacon-loaded",
	sasRoots: "/home/app/.sas/roots", sasListen: "0.0.0.0", passwordGroup: 1000,
}

func configFromEnv() (config.Simple, error) {
	cfg := config.Simple{
		Callsign: os.Getenv("BEACON_CALLSIGN"), Grid: os.Getenv("BEACON_GRID"),
		Server: config.Server{Name: os.Getenv("BEACON_NAME"), Host: os.Getenv("BEACON_MQTT_HOST"), Port: 1883},
		SSID:   15, FilterKM: 5000, CountryCode: os.Getenv("BEACON_COUNTRY"),
		Applicant: &config.Applicant{Name: os.Getenv("BEACON_OWNER"), Email: os.Getenv("BEACON_EMAIL"), AuthorizationNote: config.DefaultAuthorizationNote},
	}
	for _, field := range []struct {
		key    string
		target *uint64
	}{{"BEACON_SSID", &cfg.SSID}, {"BEACON_MQTT_PORT", &cfg.Server.Port}} {
		if v := os.Getenv(field.key); v != "" {
			n, e := strconv.ParseUint(v, 10, 16)
			if e != nil {
				return cfg, fmt.Errorf("invalid %s", field.key)
			}
			*field.target = n
		}
	}
	if cfg.Grid == "" {
		return cfg, errors.New("BEACON_GRID is required")
	}
	if cfg.Callsign == "" {
		return cfg, errors.New("BEACON_CALLSIGN is required")
	}
	if cfg.Server.Name == "" {
		return cfg, errors.New("BEACON_NAME is required")
	}
	if cfg.Server.Host == "" {
		return cfg, errors.New("BEACON_MQTT_HOST is required")
	}
	if cfg.Applicant.Name == "" {
		return cfg, errors.New("BEACON_OWNER is required")
	}
	if cfg.Applicant.Email == "" {
		return cfg, errors.New("BEACON_EMAIL is required")
	}
	return cfg, cfg.Applicant.Validate()
}

func atomicWrite(path string, raw []byte, mode os.FileMode, group int) error {
	dir := filepath.Dir(path)
	f, e := os.CreateTemp(dir, ".managed-*")
	if e != nil {
		return e
	}
	defer os.Remove(f.Name())
	defer f.Close()
	if group >= 0 {
		if e = f.Chown(-1, group); e != nil {
			return e
		}
	}
	if e = f.Chmod(mode); e != nil {
		return e
	}
	if _, e = f.Write(raw); e != nil {
		return e
	}
	if e = f.Sync(); e != nil {
		return e
	}
	if e = f.Close(); e != nil {
		return e
	}
	if e = os.Rename(f.Name(), path); e != nil {
		return e
	}
	d, e := os.Open(dir)
	if e != nil {
		return e
	}
	defer d.Close()
	return d.Sync()
}

type stackSAS struct {
	gate *gate
	path string
	raw  []byte
}

func (s *stackSAS) Configure(raw []byte) error {
	if !bytes.Equal(raw, s.raw) {
		s.Disable()
		if e := atomicWrite(s.path, raw, 0644, -1); e != nil {
			return e
		}
		s.raw = raw
	}
	digest := sha256.Sum256(raw)
	s.gate.setIdentity(hex.EncodeToString(digest[:]))
	return nil
}
func (s *stackSAS) Ready() bool { return s.gate.allowed() }
func (s *stackSAS) Disable()    { s.gate.setIdentity("") }

func Status(out io.Writer) error { return stackStatus(composeStack, out) }

func stackStatus(stack stackConfig, out io.Writer) error {
	raw, e := os.ReadFile(filepath.Join(stack.data, "progress.json"))
	if errors.Is(e, os.ErrNotExist) {
		_, e = fmt.Fprintln(out, `{"phase":"starting"}`)
		return e
	}
	if e != nil {
		return e
	}
	_, e = out.Write(raw)
	return e
}

func Password(out io.Writer) error { return stackPassword(composeStack, out) }

func stackPassword(stack stackConfig, out io.Writer) error {
	raw, e := os.ReadFile(stack.password)
	if e != nil {
		return e
	}
	_, e = out.Write(raw)
	return e
}

func Run(ctx context.Context, out io.Writer) error { return run(ctx, out, composeStack) }

func run(ctx context.Context, out io.Writer, stack stackConfig) (err error) {
	readSettings := configFromEnv
	if stack.settings != "" {
		readSettings = func() (config.Simple, error) { return nativeSettings(stack.settings) }
	}
	progressPath := filepath.Join(stack.data, "progress.json")
	var last app.Progress
	report := func(p app.Progress) error {
		if p.UpdatedAt == 0 {
			p.UpdatedAt = time.Now().Unix()
		}
		raw, e := json.Marshal(p)
		if e != nil {
			return e
		}
		if e = atomicWrite(progressPath, append(raw, '\n'), 0600, -1); e != nil {
			return e
		}
		if p.Phase != last.Phase || p.LastPublished != last.LastPublished || p.Reason != last.Reason || p.EnrollmentID != last.EnrollmentID {
			fmt.Fprintln(out, string(raw))
		}
		last = p
		return nil
	}
	defer func() {
		if err != nil && !errors.Is(err, context.Canceled) {
			last.Phase = "failed"
			last.Reason = err.Error()
			last.RetryAt = 0
			last.UpdatedAt = 0
			_ = report(last)
		}
	}()
	cfgPath := filepath.Join(stack.data, "config.json")
	if _, e := os.Stat(cfgPath); errors.Is(e, os.ErrNotExist) {
		simple, e := readSettings()
		if e != nil {
			return e
		}
		if e = config.Initialize(stack.data, simple); e != nil {
			return e
		}
	} else if e != nil {
		return e
	}
	cfg, e := config.Load(cfgPath)
	if e != nil {
		return e
	}

	if cfg.Signer.BaseURL == config.DefaultOrigin {
		simple, e := readSettings()
		if e != nil {
			return e
		}
		if e = config.ApplyManagedSettings(cfgPath, simple); e != nil {
			return e
		}
		cfg, e = config.Load(cfgPath)
		if e != nil {
			return e
		}
	}
	svc, e := app.NewService(cfg)
	if e != nil {
		return e
	}
	defer svc.Close()

	if _, e = os.Stat(stack.password); errors.Is(e, os.ErrNotExist) {
		var secret [24]byte
		if _, e = rand.Read(secret[:]); e != nil {
			return e
		}
		if e = atomicWrite(stack.password, []byte(hex.EncodeToString(secret[:])+"\n"), 0640, stack.passwordGroup); e != nil {
			return e
		}
	} else if e != nil {
		return e
	}

	g := newGate(stack.broker, stack.sasURL, stack.boot, stack.loaded)
	mqttAddr := stack.mqtt
	if mqttAddr == "" {
		mqttAddr = net.JoinHostPort("", strconv.FormatUint(cfg.Station.Port, 10))
	}
	mqtt, e := net.Listen("tcp", mqttAddr)
	if e != nil {
		return e
	}
	defer mqtt.Close()
	auth, e := net.Listen("tcp", stack.auth)
	if e != nil {
		return e
	}
	defer auth.Close()
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	httpd := &http.Server{Handler: g, ReadHeaderTimeout: 3 * time.Second, ReadTimeout: 5 * time.Second, WriteTimeout: 5 * time.Second, MaxHeaderBytes: 8192}
	defer httpd.Close()
	go func() {
		if e := httpd.Serve(auth); e != nil && !errors.Is(e, http.ErrServerClosed) {
			cancel()
		}
	}()
	go func() {
		if g.relay(ctx, mqtt) != nil {
			cancel()
		}
	}()
	go func() {
		for ctx.Err() == nil {
			_ = g.check(ctx)
			if app.Wait(ctx, 2*time.Second) != nil {
				return
			}
		}
	}()
	return svc.Manage(ctx, &stackSAS{gate: g, path: filepath.Join(stack.exchange, "sas.json")}, report, stack.sasRoots, stack.sasListen)
}
