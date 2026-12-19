//go:build windows

package main

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// Дорожки продажника и клиента не разъезжаются: паузы, которых Windows не прислала, заполняются тишиной.
func TestRecTrack(t *testing.T) {
	one := func(n int, v int16) []int16 {
		s := make([]int16, n)
		for i := range s {
			s[i] = v
		}
		return s
	}
	const t0, ms = uint64(1_000_000), uint64(10_000) // время — в сотнях наносекунд
	tr := &recTrack{}
	tr.add(one(recRate/10, 1), t0, t0)
	tr.add(one(recRate/10, 2), t0+500*ms, t0) // полсекунды спустя
	got := tr.take(recRate)                   // просим секунду: хвоста ещё нет — тишина
	if len(got) != recRate || got[0] != 1 || got[recRate/10] != 0 || got[recRate/2-1] != 0 || got[recRate/2] != 2 || got[recRate*6/10] != 0 {
		t.Fatalf("куски не на своих местах: %d", len(got))
	}
	tr.add(one(recRate/10, 3), t0+1200*ms, t0) // после того как секунду уже отдали
	got = tr.take(recRate * 3 / 2)
	if len(got) != recRate/2 || got[recRate/10] != 0 || got[recRate/5] != 3 {
		t.Fatalf("второй кусок: %d", len(got))
	}
	if tr.take(recRate) != nil {
		t.Fatal("отданное второй раз не отдаём")
	}
	if loud(one(1600, 20)) || !loud(one(1600, 500)) {
		t.Fatal("тишина и голос перепутаны")
	}
}

// Запись, которая ещё не дошла до сервера: на диске зашифрована, видна только тому, кто её записал.
func TestCallFiles(t *testing.T) {
	t.Setenv("LOCALAPPDATA", t.TempDir())
	data := bytes.Repeat([]byte("ID3 разговор с клиентом "), 3000)
	a := callMeta{UID: "0123456789abcdef0123456789abcdef", User: 7, At: 2000, Sec: 61, Phone: "77000001241", Sure: true, Mime: "audio/mpeg", Size: len(data)}
	b := a
	b.UID, b.At = "1123456789abcdef0123456789abcdef", 1000
	c := a
	c.UID, c.User = "2123456789abcdef0123456789abcdef", 8
	for _, m := range []callMeta{a, b, c} {
		if err := callSave(m, data); err != nil {
			t.Fatal(err)
		}
	}
	raw, _ := os.ReadFile(filepath.Join(callsTmpDir(), a.UID+".bin"))
	if len(raw) < len(data) || bytes.Contains(raw, []byte("разговор")) || bytes.Contains(raw, []byte("77000001241")) {
		t.Fatal("на диске открытая запись")
	}
	m, got, err := callLoad(a.UID)
	if err != nil || m != a || !bytes.Equal(got, data) {
		t.Fatalf("прочитали не то: %v %+v", err, m)
	}
	if l := callPending(7); len(l) != 2 || l[0].UID != b.UID || l[1].UID != a.UID {
		t.Fatalf("ждут отправки: %+v", l)
	}
	if len(callPending(9)) != 0 {
		t.Fatal("чужие записи")
	}
	if _, _, err := callLoad(`..\..\x`); err == nil {
		t.Fatal("путь вместо номера")
	}
	old := time.Now().Add(-callKeep - time.Hour)
	os.Chtimes(filepath.Join(callsTmpDir(), b.UID+".bin"), old, old)
	if l := callPending(7); len(l) != 1 {
		t.Fatalf("старая запись, которую сервер уже не возьмёт: %+v", l)
	}
}
