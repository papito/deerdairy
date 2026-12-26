package app_test

import (
	"testing"

	"golang.org/x/sys/windows"
)

func TestNobodyCanTakeOverThePort(t *testing.T) {
	port := startApp(t, t.TempDir()).Port()
	socket, err := windows.Socket(windows.AF_INET, windows.SOCK_STREAM, windows.IPPROTO_TCP)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = windows.Closesocket(socket) }()
	if err := windows.SetsockoptInt(socket, windows.SOL_SOCKET, windows.SO_REUSEADDR, 1); err != nil {
		t.Fatal(err)
	}
	if err := windows.Bind(socket, &windows.SockaddrInet4{Port: port, Addr: [4]byte{127, 0, 0, 1}}); err == nil {
		t.Error("another socket can use the port")
	}
}
