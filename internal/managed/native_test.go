package managed

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/BI8SYN/rf-link-server-beacon/internal/config"
	"testing"
)

func TestNativeSettings(t *testing.T) {
	const valid = `{"callsign":"ab1cd","grid":"OL15ic","server":{"name":"RF Link","host":"mqtt.example.com"},"applicant":{"name":"Operator","email":"operator@example.com"}}`
	for _, tc := range []struct {
		name, raw string
		wantPort  uint64
	}{
		{"default", valid, 1883},
		{"custom", strings.Replace(valid, `"host":`, `"port":31883,"host":`, 1), 31883},
		{"invalid_grid", strings.Replace(valid, "OL15ic", "bad", 1), 0},
		{"invalid_applicant", strings.Replace(valid, "operator@example.com", "bad", 1), 0},
		{"missing_applicant", strings.Split(valid, `,"applicant"`)[0] + `}`, 0},
		{"trust_override", strings.Replace(valid, `"callsign":`, `"service_url":"http://127.0.0.1:8888","callsign":`, 1), 0},
		{"unknown", strings.Replace(valid, `"callsign":`, `"unknown":true,"callsign":`, 1), 0},
		{"duplicate", strings.Replace(valid, `"callsign":`, `"callsign":"AB1CD","callsign":`, 1), 0},
		{"oversize", valid + strings.Repeat(" ", 65536), 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg, err := nativeSettings(writeSettings(t, tc.raw))
			if tc.wantPort == 0 {
				if err == nil {
					t.Fatal("accepted invalid settings")
				}
				return
			}
			if err != nil || cfg.Server.Port != tc.wantPort || cfg.SSID != 15 || cfg.Applicant.AuthorizationNote == "" {
				t.Fatalf("settings: %+v, %v", cfg, err)
			}
		})
	}
	for _, port := range []int{0, 80, 8080, 8081, 11883, 18083, 4370, 5370, 65536} {
		raw := strings.Replace(valid, `"host":`, fmt.Sprintf(`"port":%d,"host":`, port), 1)
		if _, err := nativeSettings(writeSettings(t, raw)); err == nil {
			t.Errorf("accepted port %d", port)
		}
	}
	settings := writeSettings(t, valid)
	dir := t.TempDir()
	cfg, err := nativeSettings(settings)
	if err != nil {
		t.Fatal(err)
	}
	if err := config.Initialize(dir, cfg); err != nil {
		t.Fatal(err)
	}
	saved := filepath.Join(dir, "config.json")
	if port, err := ValidateNative(settings, saved); err != nil || port != 1883 {
		t.Fatalf("same callsign gives %d, %v", port, err)
	}
	settings = writeSettings(t, strings.Replace(valid, "ab1cd", "XY2ZZ", 1))
	if _, err := ValidateNative(settings, saved); err == nil {
		t.Fatal("accepted a different callsign for existing data")
	}
}

func TestNativeStackSettings(t *testing.T) {
	stack := nativeStack()
	if stack.mqtt != "" || stack.auth != "127.0.0.1:8081" ||
		stack.sasListen != "127.0.0.1" || stack.sasRoots != nativeData+"/sas/roots" || stack.broker != "127.0.0.1:11883" ||
		stack.sasURL != "http://127.0.0.1:8080" || stack.passwordGroup != -1 {
		t.Fatalf("native services must use local addresses and inherit the dashboard group: %+v", stack)
	}
}

func writeSettings(t *testing.T, raw string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "settings.json")
	if err := os.WriteFile(path, []byte(raw), 0600); err != nil {
		t.Fatal(err)
	}
	return path
}
