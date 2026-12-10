package main

import (
	"fmt"
	"net"
	"testing"
	"time"
)

// Приложение сотрудника находит сервер: вопрос по UDP, ответ с портом и версией.
func TestDiscovery(t *testing.T) {
	setupServer(t)
	pc, err := net.ListenPacket("udp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer pc.Close()
	port := pc.LocalAddr().(*net.UDPAddr).Port
	go answerDiscovery(pc, port)

	got := discoverServers(port, 800*time.Millisecond)
	want := fmt.Sprintf("http://localhost:%d", port)
	if len(got) != 1 || got[0] != want {
		t.Fatalf("нашли %v, ждали [%s]", got, want)
	}

	// на чужой вопрос сервер молчит
	c, err := net.ListenPacket("udp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	c.WriteTo([]byte("HELLO"), pc.LocalAddr())
	c.SetReadDeadline(time.Now().Add(300 * time.Millisecond))
	if n, _, err := c.ReadFrom(make([]byte, 64)); err == nil {
		t.Fatalf("сервер ответил на чужой вопрос (%d байт)", n)
	}
}

// Адреса не из локальной сети не получают ответа.
func TestDiscoveryOnlyLAN(t *testing.T) {
	for ip, want := range map[string]bool{"192.168.0.5": true, "10.1.2.3": true, "127.0.0.1": true, "8.8.8.8": false, "203.0.113.7": false} {
		if isPrivateIP(net.ParseIP(ip)) != want {
			t.Errorf("%s: ждали %v", ip, want)
		}
	}
}
