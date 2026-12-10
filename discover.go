package main

// Поиск сервера в сети офиса. Приложение на компьютере сотрудника не знает адрес сервера:
// оно рассылает по сети вопрос «QOLDAU?», сервер отвечает, кто он и на каком порту.
// Отвечаем только адресам из локальной сети, как и сам сайт (lanOnly).

import (
	"encoding/json"
	"fmt"
	"log"
	"net"
	"sort"
	"time"
)

const discoverQuestion = "QOLDAU?"

// discoverPort: порт, на котором сотрудники ищут сервер (UDP). Совпадает с обычным портом программы.
const discoverPort = 8080

type discoverAnswer struct {
	App     string `json:"app"`
	Port    int    `json:"port"`
	Company string `json:"company"`
	Version string `json:"version"`
}

func isPrivateIP(ip net.IP) bool {
	for _, n := range privateNets {
		if ip != nil && n.Contains(ip) {
			return true
		}
	}
	return false
}

// serveDiscovery отвечает на вопросы приложений сотрудников, пока программа работает.
func serveDiscovery(stop <-chan struct{}, port int) {
	pc, err := net.ListenPacket("udp4", fmt.Sprintf(":%d", port))
	if err != nil {
		log.Printf("Поиск сервера сотрудниками не работает: %v", err)
		return
	}
	if stop != nil {
		go func() { <-stop; pc.Close() }()
	}
	answerDiscovery(pc, port)
}

func answerDiscovery(pc net.PacketConn, port int) {
	buf := make([]byte, 64)
	for {
		n, from, err := pc.ReadFrom(buf)
		if err != nil {
			return
		}
		ua, ok := from.(*net.UDPAddr)
		if !ok || !isPrivateIP(ua.IP) || string(buf[:n]) != discoverQuestion {
			continue
		}
		b, _ := json.Marshal(discoverAnswer{App: "qoldau", Port: port, Company: setting("company"), Version: Version})
		pc.WriteTo(b, from)
	}
}

// discoverServers рассылает вопрос по всем сетям компьютера и собирает ответы.
// Возвращает адреса вида http://192.168.0.96:8080, без повторов.
func discoverServers(port int, wait time.Duration) []string {
	pc, err := net.ListenPacket("udp4", ":0")
	if err != nil {
		return nil
	}
	defer pc.Close()
	targets := []string{"255.255.255.255", "127.0.0.1"}
	addrs, _ := net.InterfaceAddrs()
	for _, a := range addrs {
		ipn, ok := a.(*net.IPNet)
		if !ok || ipn.IP.To4() == nil || ipn.IP.IsLoopback() {
			continue
		}
		ip, mask := ipn.IP.To4(), ipn.Mask
		if len(mask) == 16 {
			mask = mask[12:]
		}
		bc := make(net.IP, 4)
		for i := range bc {
			bc[i] = ip[i] | ^mask[i]
		}
		targets = append(targets, bc.String())
	}
	send := func() {
		for _, t := range targets {
			pc.WriteTo([]byte(discoverQuestion), &net.UDPAddr{IP: net.ParseIP(t), Port: port})
		}
	}
	send()
	seen := map[string]bool{}
	var out []string
	buf := make([]byte, 512)
	resend := time.Now().Add(wait / 2)
	for end := time.Now().Add(wait); time.Now().Before(end); {
		pc.SetReadDeadline(time.Now().Add(100 * time.Millisecond))
		n, from, err := pc.ReadFrom(buf)
		if err != nil {
			if time.Now().After(resend) { // вопрос мог потеряться
				send()
				resend = end
			}
			continue
		}
		var a discoverAnswer
		ua, ok := from.(*net.UDPAddr)
		if !ok || json.Unmarshal(buf[:n], &a) != nil || a.App != "qoldau" || a.Port == 0 {
			continue
		}
		host := ua.IP.String()
		if ua.IP.IsLoopback() {
			host = "localhost"
		}
		u := fmt.Sprintf("http://%s:%d", host, a.Port)
		if !seen[u] {
			seen[u] = true
			out = append(out, u)
		}
	}
	// сначала адреса в сети, localhost последним: на компьютере сотрудника его не бывает
	sort.SliceStable(out, func(i, j int) bool { return out[j] == fmt.Sprintf("http://localhost:%d", port) })
	return out
}
