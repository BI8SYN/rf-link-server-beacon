package managed

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/BI8SYN/rf-link-server-beacon/internal/config"
)

const nativeData = "/var/lib/rf-link-server"

func nativeStack() stackConfig {
	return stackConfig{
		data: nativeData + "/beacon", exchange: nativeData + "/exchange",
		password: nativeData + "/dashboard/password", settings: "/etc/rf-link-server/settings.json",
		auth: "127.0.0.1:8081", broker: "127.0.0.1:11883", sasURL: "http://127.0.0.1:8080",
		boot: nativeData + "/broker-marker/boot", loaded: nativeData + "/sas-marker/loaded",
		sasRoots: nativeData + "/sas/roots", sasListen: "127.0.0.1", passwordGroup: -1,
	}
}

func nativeSettings(path string) (config.Simple, error) {
	settings, err := config.LoadManagedSettings(path)
	if err != nil {
		return settings, err
	}
	port := settings.Server.Port
	// Leave the internal services and the two EMQX distribution ports local.
	if port < 1024 || port == 4370 || port == 5370 || port == 8080 ||
		port == 8081 || port == 11883 || port == 18083 {
		return settings, errors.New("MQTT port must be unprivileged and distinct from the internal service ports")
	}
	return settings, nil
}

func ValidateNative(settingsPath, existingConfig string) (uint64, error) {
	settings, err := nativeSettings(settingsPath)
	if err != nil {
		return 0, err
	}
	if _, err = os.Stat(existingConfig); !errors.Is(err, os.ErrNotExist) {
		if err != nil {
			return 0, err
		}
		current, err := config.Load(existingConfig)
		if err != nil {
			return 0, err
		}
		if current.Signer.BaseURL != config.DefaultOrigin || current.Callsign != strings.ToUpper(settings.Callsign) {
			return 0, errors.New("settings differ from the existing native stack identity")
		}
	}
	return settings.Server.Port, nil
}

func NativeCommand(ctx context.Context, args []string, out io.Writer) error {
	stack := nativeStack()
	if len(args) == 1 {
		switch args[0] {
		case "run":
			return run(ctx, out, stack)
		case "status":
			return stackStatus(stack, out)
		case "dashboard-password":
			return stackPassword(stack, out)
		}
	}
	if len(args) == 2 && args[0] == "validate" {
		port, err := ValidateNative(args[1], stack.data+"/config.json")
		if err != nil {
			return err
		}
		_, err = fmt.Fprintln(out, port)
		return err
	}
	return errors.New("usage: native-stack run|status|dashboard-password|validate SETTINGS")
}
