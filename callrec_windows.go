//go:build windows && panetest

package main

// Запись звонка WhatsApp — проба (calltest_windows.go), в рабочую программу пока не входит.
//
// Звонок идёт внутри вкладки WhatsApp. Страницу WhatsApp не трогаем: две дорожки берём у Windows.
//   - продажник — микрофон, тот же самый, который сейчас держит WhatsApp;
//   - клиент — звук, который выводит сама программа (process loopback: только процесс звука движка,
//     музыка и другие программы в запись не попадают). Не вышло — весь звук компьютера.
// Когда звонок начался и кончился, видно по звуку: вкладка держит микрофон и одновременно что-то играет.
// Голосовое сообщение держит только микрофон — такую запись выбрасываем.

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"os"
	"runtime"
	"sync"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

const (
	recRate = 16000         // для речи хватает
	recMax  = 2 * time.Hour // на случай, если конец звонка не увидели
)

var (
	mmdevapi          = windows.NewLazySystemDLL("mmdevapi.dll")
	procActivateAudio = mmdevapi.NewProc("ActivateAudioInterfaceAsync")
	procQPC           = kernel32.NewProc("QueryPerformanceCounter")
	procQPF           = kernel32.NewProc("QueryPerformanceFrequency")

	iidUnknown         = windows.GUID{Data4: [8]byte{0xC0, 0, 0, 0, 0, 0, 0, 0x46}}
	iidAgile           = windows.GUID{Data1: 0x94EA2B94, Data2: 0xE9CC, Data3: 0x49E0, Data4: [8]byte{0xC0, 0xFF, 0xEE, 0x64, 0xCA, 0x8F, 0x5B, 0x90}}
	iidActivateDone    = windows.GUID{Data1: 0x41D949AB, Data2: 0x9862, Data3: 0x444A, Data4: [8]byte{0x80, 0xF6, 0xC2, 0x61, 0x33, 0x4D, 0xA5, 0xEB}}
	iidAudioClient     = windows.GUID{Data1: 0x1CB9AD4C, Data2: 0xDBFA, Data3: 0x4C32, Data4: [8]byte{0xB1, 0x78, 0xC2, 0xF5, 0x68, 0xA7, 0x03, 0xB2}}
	iidCaptureClient   = windows.GUID{Data1: 0xC8ADBD64, Data2: 0xE71E, Data3: 0x48A0, Data4: [8]byte{0xA4, 0xDE, 0x18, 0x5C, 0x39, 0x5C, 0xD3, 0x17}}
	iidSessionManager2 = windows.GUID{Data1: 0x77AA99A0, Data2: 0x1BD6, Data3: 0x484F, Data4: [8]byte{0x8B, 0xC7, 0x2C, 0x65, 0x4C, 0x9A, 0x9B, 0x6F}}
	iidSessionControl2 = windows.GUID{Data1: 0xBFB7FF88, Data2: 0x7239, Data3: 0x4FC9, Data4: [8]byte{0x8F, 0xA2, 0x07, 0xC9, 0x50, 0xBE, 0x9C, 0x6D}}
)

const (
	flowRender  = 0
	flowCapture = 1
	clsctxAll   = 0x17
)

func qpc100ns() uint64 {
	var c, f int64
	procQPC.Call(uintptr(unsafe.Pointer(&c)))
	procQPF.Call(uintptr(unsafe.Pointer(&f)))
	if f == 0 {
		return 0
	}
	return uint64(float64(c) * 1e7 / float64(f))
}

func hrErr(what string, hr uintptr) error { return fmt.Errorf("%s: код %08x", what, uint32(hr)) }

func audioEnum() (*comObj, error) {
	var e *comObj
	hr, _, _ := procCoCreateInst.Call(uintptr(unsafe.Pointer(&clsidDeviceEnum)), 0, clsctxAll, uintptr(unsafe.Pointer(&iidDeviceEnum)), uintptr(unsafe.Pointer(&e)))
	if int32(hr) < 0 || e == nil {
		return nil, hrErr("звук Windows", hr)
	}
	return e, nil
}

// ---------- кто сейчас держит микрофон и играет звук ----------

// childPIDs: все потомки процесса (движок WebView2 — потомок нашей программы), сам процесс не входит.
func childPIDs(root uint32) map[uint32]bool {
	out := map[uint32]bool{}
	snap, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return out
	}
	defer windows.CloseHandle(snap)
	kids := map[uint32][]uint32{}
	var pe windows.ProcessEntry32
	pe.Size = uint32(unsafe.Sizeof(pe))
	for err = windows.Process32First(snap, &pe); err == nil; err = windows.Process32Next(snap, &pe) {
		kids[pe.ParentProcessID] = append(kids[pe.ParentProcessID], pe.ProcessID)
	}
	queue := []uint32{root}
	for len(queue) > 0 {
		p := queue[0]
		queue = queue[1:]
		for _, k := range kids[p] {
			if k != root && !out[k] {
				out[k] = true
				queue = append(queue, k)
			}
		}
	}
	return out
}

// activeDevice: номер устройства, на котором процессы pids сейчас держат звук (flow — микрофон или вывод), и сам процесс.
// "" — нигде.
func activeDevice(enum *comObj, flow uintptr, pids map[uint32]bool) (string, uint32) {
	var coll *comObj
	if hr := enum.call(3, flow, 1, uintptr(unsafe.Pointer(&coll))); int32(hr) < 0 || coll == nil { // EnumAudioEndpoints(DEVICE_STATE_ACTIVE)
		return "", 0
	}
	defer coll.release()
	var n uint32
	coll.call(3, uintptr(unsafe.Pointer(&n)))
	for i := uint32(0); i < n; i++ {
		var dev *comObj
		if hr := coll.call(4, uintptr(i), uintptr(unsafe.Pointer(&dev))); int32(hr) < 0 || dev == nil {
			continue
		}
		pid := deviceBusy(dev, pids)
		id := ""
		if pid != 0 {
			id = dev.str(5) // GetId
		}
		dev.release()
		if pid != 0 {
			return id, pid
		}
	}
	return "", 0
}

func deviceBusy(dev *comObj, pids map[uint32]bool) uint32 {
	var mgr, list *comObj
	if hr := dev.call(3, uintptr(unsafe.Pointer(&iidSessionManager2)), clsctxAll, 0, uintptr(unsafe.Pointer(&mgr))); int32(hr) < 0 || mgr == nil {
		return 0
	}
	defer mgr.release()
	if hr := mgr.call(5, uintptr(unsafe.Pointer(&list))); int32(hr) < 0 || list == nil { // GetSessionEnumerator
		return 0
	}
	defer list.release()
	var n int32
	list.call(3, uintptr(unsafe.Pointer(&n)))
	for i := int32(0); i < n; i++ {
		var s, s2 *comObj
		if hr := list.call(4, uintptr(i), uintptr(unsafe.Pointer(&s))); int32(hr) < 0 || s == nil {
			continue
		}
		hr := s.call(0, uintptr(unsafe.Pointer(&iidSessionControl2)), uintptr(unsafe.Pointer(&s2)))
		s.release()
		if int32(hr) < 0 || s2 == nil {
			continue
		}
		var state int32
		var pid uint32
		s2.call(3, uintptr(unsafe.Pointer(&state))) // GetState: 1 — звук идёт
		s2.call(14, uintptr(unsafe.Pointer(&pid)))  // GetProcessId
		s2.release()
		if state == 1 && pids[pid] {
			return pid
		}
	}
	return 0
}

// ---------- одна дорожка ----------

type recTrack struct {
	mu     sync.Mutex
	pcm    []int16
	frames int64
	peak   int    // самая громкая точка
	how    string // откуда берём звук (для журнала пробы)
	err    error
}

type waveFormat struct {
	Tag, Channels          uint16
	Rate, BytesPerSec      uint32
	BlockAlign, Bits, Size uint16
}

const (
	streamLoopback    = 0x00020000
	streamAutoConvert = 0x80000000
	streamGoodQuality = 0x08000000
)

// add кладёт кусок звука на своё место по времени: когда никто не говорит, Windows может не присылать ничего,
// и без пауз дорожки продажника и клиента разъехались бы.
func (t *recTrack) add(s []int16, at, t0 uint64) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.frames += int64(len(s))
	if at > t0 {
		want := int((at - t0) * recRate / 1e7)
		if gap := want - len(t.pcm); gap > recRate/16 && want < int(recMax.Seconds())*recRate { // больше 60 мс
			t.pcm = append(t.pcm, make([]int16, gap)...)
		}
	}
	if len(t.pcm) < int(recMax.Seconds())*recRate {
		t.pcm = append(t.pcm, s...)
	}
}

// capture пишет дорожку, пока не закроют stop. Свой поток: Core Audio привязан к потоку.
func (t *recTrack) capture(open func() (*comObj, string, error), loopback, mute bool, t0 uint64, stop <-chan struct{}, wg *sync.WaitGroup) {
	defer wg.Done()
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	windows.CoInitializeEx(0, windows.COINIT_MULTITHREADED)
	defer windows.CoUninitialize()
	err := func() error {
		cl, how, err := open()
		if err != nil {
			return err
		}
		defer cl.release()
		t.mu.Lock()
		t.how = how
		t.mu.Unlock()
		f := waveFormat{Tag: 1, Channels: 1, Rate: recRate, BytesPerSec: recRate * 2, BlockAlign: 2, Bits: 16}
		flags := uintptr(streamAutoConvert | streamGoodQuality)
		if loopback {
			flags |= streamLoopback
		}
		if hr := cl.call(3, 0, flags, 2_000_000, 0, uintptr(unsafe.Pointer(&f)), 0); int32(hr) < 0 { // Initialize, запас 200 мс
			return hrErr(how+": не открылось", hr)
		}
		var cap *comObj
		if hr := cl.call(14, uintptr(unsafe.Pointer(&iidCaptureClient)), uintptr(unsafe.Pointer(&cap))); int32(hr) < 0 || cap == nil { // GetService
			return hrErr(how+": нет записи", hr)
		}
		defer cap.release()
		if hr := cl.call(10); int32(hr) < 0 { // Start
			return hrErr(how+": не запустилось", hr)
		}
		defer cl.call(11) // Stop
		tick := time.NewTicker(20 * time.Millisecond)
		defer tick.Stop()
		for {
			select {
			case <-stop:
				return nil
			case <-tick.C:
			}
			for {
				var next, n, fl uint32
				if hr := cap.call(5, uintptr(unsafe.Pointer(&next))); int32(hr) < 0 { // GetNextPacketSize
					return hrErr(how+": прервалось", hr) // например, выдернули наушники
				}
				if next == 0 {
					break
				}
				var data *int16
				var pos, at uint64
				if hr := cap.call(3, uintptr(unsafe.Pointer(&data)), uintptr(unsafe.Pointer(&n)), uintptr(unsafe.Pointer(&fl)), uintptr(unsafe.Pointer(&pos)), uintptr(unsafe.Pointer(&at))); int32(hr) < 0 {
					return hrErr(how+": прервалось", hr)
				}
				if n == 0 {
					break
				}
				s := make([]int16, n)
				if data != nil && fl&2 == 0 { // 2 — AUDCLNT_BUFFERFLAGS_SILENT
					copy(s, unsafe.Slice(data, n))
				}
				for _, v := range s {
					t.peak = max(t.peak, int(v), -int(v))
				}
				if mute {
					clear(s) // самопроверка: только уровень, голос не остаётся
				}
				cap.call(4, uintptr(n)) // ReleaseBuffer
				t.add(s, at, t0)
			}
		}
	}()
	if err != nil {
		t.mu.Lock()
		t.err = err
		t.mu.Unlock()
	}
}

// openDevice: устройство id (пусто — по умолчанию) как источник звука.
func openDevice(flow uintptr, id, how string) (*comObj, string, error) {
	enum, err := audioEnum()
	if err != nil {
		return nil, how, err
	}
	defer enum.release()
	var dev, cl *comObj
	if id != "" {
		p := wstr(id)
		enum.call(5, uintptr(unsafe.Pointer(p)), uintptr(unsafe.Pointer(&dev))) // GetDevice
		runtime.KeepAlive(p)
	}
	if dev == nil {
		if hr := enum.call(4, flow, 0, uintptr(unsafe.Pointer(&dev))); int32(hr) < 0 || dev == nil {
			return nil, how, hrErr(how+": устройства нет", hr)
		}
	}
	defer dev.release()
	if hr := dev.call(3, uintptr(unsafe.Pointer(&iidAudioClient)), clsctxAll, 0, uintptr(unsafe.Pointer(&cl))); int32(hr) < 0 || cl == nil {
		return nil, how, hrErr(how, hr)
	}
	return cl, how, nil
}

// activateDone — ответ ActivateAudioInterfaceAsync. На чужие вопросы (IMarshal и прочее) отвечает «нет такого»:
// Windows вызывает его из своего потока.
type activateDone struct {
	vtbl *[4]uintptr
	ch   chan struct{}
}

var activateDoneVtbl = [4]uintptr{
	windows.NewCallback(func(this *activateDone, iid *windows.GUID, out *uintptr) uintptr {
		if iid != nil && out != nil && (*iid == iidUnknown || *iid == iidAgile || *iid == iidActivateDone) {
			*out = uintptr(unsafe.Pointer(this))
			return 0
		}
		if out != nil {
			*out = 0
		}
		return 0x80004002 // E_NOINTERFACE
	}),
	windows.NewCallback(func(this *activateDone) uintptr { return 1 }),
	windows.NewCallback(func(this *activateDone) uintptr { return 1 }),
	windows.NewCallback(func(this *activateDone, op uintptr) uintptr {
		select {
		case this.ch <- struct{}{}:
		default:
		}
		return 0
	}),
}

var activateKeep []*activateDone // Windows держит ссылку: живут до конца программы

var activateMu sync.Mutex

// openOwnSound: звук, который выводят процесс pid и его потомки (Windows 10 2004 и новее).
func openOwnSound(pid uint32) (*comObj, string, error) {
	const how = "звук звонка"
	if procActivateAudio.Find() != nil {
		return nil, how, errors.New("нет ActivateAudioInterfaceAsync")
	}
	params := struct {
		Type int32 // 1 — process loopback
		PID  uint32
		Mode int32 // 0 — вместе с потомками
	}{1, pid, 0}
	prop := struct {
		VT         uint16
		r1, r2, r3 uint16
		Size       uint32
		_          uint32
		Data       unsafe.Pointer
	}{VT: 65, Size: uint32(unsafe.Sizeof(params)), Data: unsafe.Pointer(&params)} // VT_BLOB
	done := &activateDone{vtbl: &activateDoneVtbl, ch: make(chan struct{}, 1)}
	activateMu.Lock()
	activateKeep = append(activateKeep, done)
	activateMu.Unlock()
	path := wstr(`VAD\Process_Loopback`)
	var op, cl *comObj
	hr, _, _ := procActivateAudio.Call(uintptr(unsafe.Pointer(path)), uintptr(unsafe.Pointer(&iidAudioClient)), uintptr(unsafe.Pointer(&prop)), uintptr(unsafe.Pointer(done)), uintptr(unsafe.Pointer(&op)))
	runtime.KeepAlive(path)
	if int32(hr) < 0 || op == nil {
		return nil, how, hrErr(how, hr)
	}
	defer op.release()
	select {
	case <-done.ch:
	case <-time.After(3 * time.Second):
		return nil, how, errors.New(how + ": Windows не ответила")
	}
	runtime.KeepAlive(&params)
	runtime.KeepAlive(&prop)
	var res int32
	if hr := op.call(3, uintptr(unsafe.Pointer(&res)), uintptr(unsafe.Pointer(&cl))); int32(hr) < 0 || res < 0 || cl == nil { // GetActivateResult
		return nil, how, hrErr(how, uintptr(uint32(res)))
	}
	return cl, how, nil
}

// ---------- запись разговора ----------

type callRec struct {
	mic, far *recTrack
	start    time.Time
	stop     chan struct{}
	wg       sync.WaitGroup
}

// startCallRec: micID и pid — микрофон, который держит WhatsApp, и процесс звука движка: через него же идёт и голос
// клиента (по нашему собственному процессу Windows отдаёт тишину). mute — в дорожку микрофона вместо голоса тишина (самопроверка).
func startCallRec(micID string, pid uint32, mute bool) *callRec {
	r := &callRec{mic: &recTrack{}, far: &recTrack{}, start: time.Now(), stop: make(chan struct{})}
	t0 := qpc100ns()
	r.wg.Add(2)
	go r.mic.capture(func() (*comObj, string, error) { return openDevice(flowCapture, micID, "микрофон") }, false, mute, t0, r.stop, &r.wg)
	go r.far.capture(func() (*comObj, string, error) {
		cl, how, err := openOwnSound(pid)
		if err == nil {
			return cl, how, nil
		}
		cl, how, err2 := openDevice(flowRender, "", "весь звук компьютера ("+err.Error()+")")
		return cl, how, err2
	}, true, false, t0, r.stop, &r.wg)
	return r
}

func (r *callRec) finish() {
	close(r.stop)
	r.wg.Wait()
}

// heard: доля времени, когда на дорожке говорят (куски по 100 мс громче тихого шума).
func (t *recTrack) heard() float64 {
	const n = recRate / 10
	loud, all := 0, 0
	for i := 0; i+n <= len(t.pcm); i += n {
		var sum float64
		for _, v := range t.pcm[i : i+n] {
			sum += float64(v) * float64(v)
		}
		all++
		if math.Sqrt(sum/n) > 130 { // примерно −48 дБ
			loud++
		}
	}
	if all == 0 {
		return 0
	}
	return float64(loud) / float64(all)
}

func (r *callRec) seconds() float64 {
	return float64(max(len(r.mic.pcm), len(r.far.pcm))) / recRate
}

// wav: слева продажник, справа клиент — потом можно слушать и по отдельности.
func (r *callRec) wav() []byte {
	n := max(len(r.mic.pcm), len(r.far.pcm))
	var b bytes.Buffer
	b.Grow(44 + n*4)
	b.WriteString("RIFF")
	binary.Write(&b, binary.LittleEndian, uint32(36+n*4))
	b.WriteString("WAVEfmt ")
	binary.Write(&b, binary.LittleEndian, uint32(16))
	binary.Write(&b, binary.LittleEndian, waveFormat{Tag: 1, Channels: 2, Rate: recRate, BytesPerSec: recRate * 4, BlockAlign: 4, Bits: 16}.head())
	b.WriteString("data")
	binary.Write(&b, binary.LittleEndian, uint32(n*4))
	s := make([]byte, n*4)
	for i := 0; i < n; i++ {
		if i < len(r.mic.pcm) {
			binary.LittleEndian.PutUint16(s[i*4:], uint16(r.mic.pcm[i]))
		}
		if i < len(r.far.pcm) {
			binary.LittleEndian.PutUint16(s[i*4+2:], uint16(r.far.pcm[i]))
		}
	}
	b.Write(s)
	return b.Bytes()
}

// head: первые 16 байт формата — в файле WAV размер добавки не пишется.
func (f waveFormat) head() any {
	return struct {
		Tag, Channels     uint16
		Rate, BytesPerSec uint32
		BlockAlign, Bits  uint16
	}{f.Tag, f.Channels, f.Rate, f.BytesPerSec, f.BlockAlign, f.Bits}
}

// callWatch следит за звуком вкладки. onStart — похоже на звонок (запись уже идёт), onEnd — кончился.
// Голосовое сообщение (микрофон без звука в ответ) не отдаётся.
func callWatch(mute bool, quit <-chan struct{}, onStart func(), onEnd func(r *callRec), logf func(string, ...any)) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	windows.CoInitializeEx(0, windows.COINIT_MULTITHREADED)
	defer windows.CoUninitialize()
	enum, err := audioEnum()
	if err != nil {
		logf("звук Windows недоступен: %v", err)
		return
	}
	defer enum.release()
	const step = 250 * time.Millisecond
	tick := time.NewTicker(step)
	defer tick.Stop()
	var rec *callRec
	var both, micOff, allOff time.Duration
	shown := false
	end := func() {
		rec.finish()
		if shown {
			onEnd(rec)
		} else {
			logf("микрофон включался на %.0f с без звука в ответ (голосовое сообщение) — не записываю", rec.seconds())
		}
		rec, shown, both, micOff, allOff = nil, false, 0, 0, 0
	}
	for {
		select {
		case <-quit:
			if rec != nil {
				end()
			}
			return
		case <-tick.C:
		}
		kids := childPIDs(uint32(os.Getpid()))
		mic, pid := activeDevice(enum, flowCapture, kids)
		if rec == nil {
			if mic != "" {
				rec = startCallRec(mic, pid, mute)
			}
			continue
		}
		out, _ := activeDevice(enum, flowRender, kids)
		if mic != "" && out != "" {
			both += step
		}
		if !shown && both >= time.Second {
			shown = true
			onStart()
		}
		if mic == "" {
			micOff += step
		} else {
			micOff = 0
		}
		if mic == "" && out == "" {
			allOff += step
		} else {
			allOff = 0
		}
		// в звонке микрофон могут выключить: пока слышен собеседник, звонок продолжается
		if allOff >= 1500*time.Millisecond || micOff >= time.Second && !shown || micOff >= 2*time.Minute || time.Since(rec.start) > recMax {
			end()
		}
	}
}
