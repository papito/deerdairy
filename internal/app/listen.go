package app

import (
	"context"
	"log/slog"
	"net"
	"slices"
	"strconv"

	"github.com/papito/deerdairy/internal/settings"
)

// refusedPorts are those above 1023 that browsers do not connect to: https://fetch.spec.whatwg.org/#port-blocking
var refusedPorts = []int{1719, 1720, 1723, 2049, 3659, 4045, 4190, 5060, 5061, 6000, 6566, 6665, 6666, 6667, 6668, 6669, 6679, 6697, 10080}

func usable(port int) bool { return port > 1023 && !slices.Contains(refusedPorts, port) }

// listen uses the port in the settings. If that is taken, it uses another one for this run. If there is none, or none that
// could ever work, it picks one and keeps it, because browsers remember the microphone permission for each port.
func listen(file *settings.File) (net.Listener, error) {
	kept := int(file.Settings().Port)
	if usable(kept) {
		listener, err := listenAt(kept)
		if err == nil {
			return listener, nil
		}
		slog.Info("cannot use the saved port in this run", "error", err)
		return listenAtAny()
	}
	listener, err := listenAtAny()
	if err != nil {
		return nil, err
	}
	if err := file.Change(func(changed *settings.Settings) { changed.Port = uint16(portOf(listener)) }); err != nil {
		slog.Info("could not keep the port for the next run", "error", err)
	}
	return listener, nil
}

func listenAtAny() (net.Listener, error) {
	for {
		listener, err := listenAt(0)
		if err != nil || usable(portOf(listener)) {
			return listener, err
		}
		_ = listener.Close()
	}
}

func listenAt(port int) (net.Listener, error) {
	config := net.ListenConfig{Control: claimPort}
	return config.Listen(context.Background(), "tcp4", net.JoinHostPort("127.0.0.1", strconv.Itoa(port)))
}

func portOf(listener net.Listener) int { return listener.Addr().(*net.TCPAddr).Port }
