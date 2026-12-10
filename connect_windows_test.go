//go:build windows

package main

import "testing"

func TestPointsHere(t *testing.T) {
	for _, u := range []string{"http://localhost:8080", "http://127.0.0.1:8080"} {
		if !pointsHere(u) {
			t.Errorf("%s — это этот компьютер", u)
		}
	}
	for _, ip := range lanIPs() {
		if !pointsHere("http://" + ip + ":8080") {
			t.Errorf("%s — адрес этого компьютера", ip)
		}
	}
	for _, u := range []string{"http://192.0.2.77:8080", "http://server.example:8080", "мусор"} {
		if pointsHere(u) {
			t.Errorf("%s — не этот компьютер", u)
		}
	}
}
