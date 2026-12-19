//go:build windows

package main

// Сжатие записи звонка в MP3 средствами Windows (Media Foundation) — без чужих программ. Звук отдаётся кусками,
// пока идёт разговор, готовый файл лежит в памяти: в папки компьютера сотрудника ничего открытого не пишется.
// 16 кГц, две дорожки (слева продажник, справа клиент), около 0,25–0,4 МБ за минуту.
// Номера методов — порядок в mfobjects.h и mfreadwrite.h, он не меняется.

import (
	"encoding/binary"
	"errors"
	"runtime"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	mfplat      = windows.NewLazySystemDLL("mfplat.dll")
	mfdll       = windows.NewLazySystemDLL("mf.dll")
	mfreadwrite = windows.NewLazySystemDLL("mfreadwrite.dll")

	procMFStartup      = mfplat.NewProc("MFStartup")
	procMFMediaType    = mfplat.NewProc("MFCreateMediaType")
	procMFAttributes   = mfplat.NewProc("MFCreateAttributes")
	procMFBuffer       = mfplat.NewProc("MFCreateMemoryBuffer")
	procMFSample       = mfplat.NewProc("MFCreateSample")
	procMFStreamOn     = mfplat.NewProc("MFCreateMFByteStreamOnStream")
	procMFAudioTypes   = mfdll.NewProc("MFTranscodeGetAudioOutputAvailableTypes")
	procMFSinkWriter   = mfreadwrite.NewProc("MFCreateSinkWriterFromURL")
	procStreamOnMemory = ole32.NewProc("CreateStreamOnHGlobal")

	iidMediaType     = windows.GUID{Data1: 0x44AE0FA8, Data2: 0xEA31, Data3: 0x4109, Data4: [8]byte{0x8D, 0x2E, 0x4C, 0xAE, 0x49, 0x97, 0xC5, 0x55}}
	mfTypeAudio      = windows.GUID{Data1: 0x73647561, Data3: 0x10, Data4: [8]byte{0x80, 0, 0, 0xAA, 0, 0x38, 0x9B, 0x71}}
	mfFormatPCM      = windows.GUID{Data1: 1, Data3: 0x10, Data4: [8]byte{0x80, 0, 0, 0xAA, 0, 0x38, 0x9B, 0x71}}
	mfFormatMP3      = windows.GUID{Data1: 0x55, Data3: 0x10, Data4: [8]byte{0x80, 0, 0, 0xAA, 0, 0x38, 0x9B, 0x71}}
	mfContainerMP3   = windows.GUID{Data1: 0xE438B912, Data2: 0x83F1, Data3: 0x4DE6, Data4: [8]byte{0x9E, 0x3A, 0x9F, 0xFB, 0xC6, 0xDD, 0x24, 0xD1}}
	mfKeyContainer   = windows.GUID{Data1: 0x150FF23F, Data2: 0x4ABC, Data3: 0x478B, Data4: [8]byte{0xAC, 0x4F, 0xE1, 0x91, 0x6F, 0xBA, 0x1C, 0xCA}}
	mfKeyMajor       = windows.GUID{Data1: 0x48EBA18E, Data2: 0xF8C9, Data3: 0x4687, Data4: [8]byte{0xBF, 0x11, 0x0A, 0x74, 0xC9, 0xF9, 0x6A, 0x8F}}
	mfKeySubtype     = windows.GUID{Data1: 0xF7E34C9A, Data2: 0x42E8, Data3: 0x4714, Data4: [8]byte{0xB7, 0x4B, 0xCB, 0x29, 0xD7, 0x2C, 0x35, 0xE5}}
	mfKeyChannels    = windows.GUID{Data1: 0x37E48BF5, Data2: 0x645E, Data3: 0x4C5B, Data4: [8]byte{0x89, 0xDE, 0xAD, 0xA9, 0xE2, 0x9B, 0x69, 0x6A}}
	mfKeyRate        = windows.GUID{Data1: 0x5FAEEAE7, Data2: 0x0290, Data3: 0x4C31, Data4: [8]byte{0x9E, 0x8A, 0xC5, 0x34, 0xF6, 0x8D, 0x9D, 0xBA}}
	mfKeyBytesPerSec = windows.GUID{Data1: 0x1AAB75C8, Data2: 0xCFEF, Data3: 0x451C, Data4: [8]byte{0xAB, 0x95, 0xAC, 0x03, 0x4B, 0x8E, 0x17, 0x31}}
	mfKeyBlockAlign  = windows.GUID{Data1: 0x322DE230, Data2: 0x9EEB, Data3: 0x43BD, Data4: [8]byte{0xAB, 0x7A, 0xFF, 0x41, 0x22, 0x51, 0x54, 0x1D}}
	mfKeyBits        = windows.GUID{Data1: 0xF2DEB57F, Data2: 0x40FA, Data3: 0x4764, Data4: [8]byte{0xAA, 0x33, 0xED, 0x4F, 0x2D, 0x1F, 0xF6, 0x69}}
)

const (
	attrGetUINT32 = 7
	attrSetUINT32 = 21
	attrSetGUID   = 24
	mp3MaxBytes   = 6000 // не больше 48 кбит/с
)

// mp3Enc: вызывать из одного потока с CoInitializeEx.
type mp3Enc struct {
	mem, bs, wr *comObj
	stream      uint32
	frames      int64
	rate        int // байт в секунду
}

func (o *comObj) setU32(key *windows.GUID, v uint32) {
	o.call(attrSetUINT32, uintptr(unsafe.Pointer(key)), uintptr(v))
}

func (o *comObj) setGUID(key, v *windows.GUID) {
	o.call(attrSetGUID, uintptr(unsafe.Pointer(key)), uintptr(unsafe.Pointer(v)))
}

func (o *comObj) getU32(key *windows.GUID) uint32 {
	var v uint32
	o.call(attrGetUINT32, uintptr(unsafe.Pointer(key)), uintptr(unsafe.Pointer(&v)))
	return v
}

// mp3Type: самый высокий поток не выше mp3MaxBytes из тех, что умеет Windows для 16 кГц и двух дорожек.
func mp3Type() *comObj {
	if procMFAudioTypes.Find() != nil {
		return nil
	}
	var list, best *comObj
	if hr, _, _ := procMFAudioTypes.Call(uintptr(unsafe.Pointer(&mfFormatMP3)), 0x3F, 0, uintptr(unsafe.Pointer(&list))); int32(hr) < 0 || list == nil {
		return nil
	}
	defer list.release()
	var n, top uint32
	list.call(3, uintptr(unsafe.Pointer(&n)))
	for i := uint32(0); i < n; i++ {
		var u, t *comObj
		if hr := list.call(4, uintptr(i), uintptr(unsafe.Pointer(&u))); int32(hr) < 0 || u == nil {
			continue
		}
		hr := u.call(0, uintptr(unsafe.Pointer(&iidMediaType)), uintptr(unsafe.Pointer(&t)))
		u.release()
		if int32(hr) < 0 || t == nil {
			continue
		}
		b := t.getU32(&mfKeyBytesPerSec)
		if t.getU32(&mfKeyRate) == recRate && t.getU32(&mfKeyChannels) == 2 && b <= mp3MaxBytes && b > top {
			if best != nil {
				best.release()
			}
			best, top = t, b
			continue
		}
		t.release()
	}
	return best
}

func newMP3Enc() (*mp3Enc, error) {
	const mfVersion = 0x00020070
	if procMFStartup.Find() != nil || procMFSinkWriter.Find() != nil {
		return nil, errors.New("в Windows нет Media Foundation")
	}
	if hr, _, _ := procMFStartup.Call(mfVersion, 1); int32(hr) < 0 {
		return nil, hrErr("Media Foundation", hr)
	}
	out := mp3Type()
	if out == nil {
		return nil, errors.New("Windows не умеет сжимать в MP3")
	}
	defer out.release()
	e := &mp3Enc{rate: int(out.getU32(&mfKeyBytesPerSec))}
	var attr, in *comObj
	defer func() {
		for _, o := range []*comObj{attr, in} {
			if o != nil {
				o.release()
			}
		}
	}()
	bad := func(what string, hr uintptr) (*mp3Enc, error) { e.free(); return nil, hrErr(what, hr) }
	if hr, _, _ := procStreamOnMemory.Call(0, 1, uintptr(unsafe.Pointer(&e.mem))); int32(hr) < 0 || e.mem == nil {
		return bad("память", hr)
	}
	if hr, _, _ := procMFStreamOn.Call(uintptr(unsafe.Pointer(e.mem)), uintptr(unsafe.Pointer(&e.bs))); int32(hr) < 0 || e.bs == nil {
		return bad("поток", hr)
	}
	if hr, _, _ := procMFAttributes.Call(uintptr(unsafe.Pointer(&attr)), 1); int32(hr) < 0 || attr == nil {
		return bad("настройки", hr)
	}
	attr.setGUID(&mfKeyContainer, &mfContainerMP3)
	if hr, _, _ := procMFSinkWriter.Call(0, uintptr(unsafe.Pointer(e.bs)), uintptr(unsafe.Pointer(attr)), uintptr(unsafe.Pointer(&e.wr))); int32(hr) < 0 || e.wr == nil {
		return bad("запись MP3", hr)
	}
	if hr := e.wr.call(3, uintptr(unsafe.Pointer(out)), uintptr(unsafe.Pointer(&e.stream))); int32(hr) < 0 { // AddStream
		return bad("дорожка MP3", hr)
	}
	if hr, _, _ := procMFMediaType.Call(uintptr(unsafe.Pointer(&in))); int32(hr) < 0 || in == nil {
		return bad("формат", hr)
	}
	in.setGUID(&mfKeyMajor, &mfTypeAudio)
	in.setGUID(&mfKeySubtype, &mfFormatPCM)
	in.setU32(&mfKeyChannels, 2)
	in.setU32(&mfKeyRate, recRate)
	in.setU32(&mfKeyBits, 16)
	in.setU32(&mfKeyBlockAlign, 4)
	in.setU32(&mfKeyBytesPerSec, recRate*4)
	if hr := e.wr.call(4, uintptr(e.stream), uintptr(unsafe.Pointer(in)), 0); int32(hr) < 0 { // SetInputMediaType
		return bad("вход MP3", hr)
	}
	if hr := e.wr.call(5); int32(hr) < 0 { // BeginWriting
		return bad("начало MP3", hr)
	}
	return e, nil
}

// write: кусок звука, обе дорожки одной длины.
func (e *mp3Enc) write(left, right []int16) error {
	n := len(left)
	if n == 0 {
		return nil
	}
	var buf, smp *comObj
	if hr, _, _ := procMFBuffer.Call(uintptr(n*4), uintptr(unsafe.Pointer(&buf))); int32(hr) < 0 || buf == nil {
		return hrErr("буфер", hr)
	}
	defer buf.release()
	var p *byte
	if hr := buf.call(3, uintptr(unsafe.Pointer(&p)), 0, 0); int32(hr) < 0 || p == nil { // Lock
		return hrErr("буфер", hr)
	}
	b := unsafe.Slice(p, n*4)
	for i := range left {
		binary.LittleEndian.PutUint16(b[i*4:], uint16(left[i]))
		binary.LittleEndian.PutUint16(b[i*4+2:], uint16(right[i]))
	}
	buf.call(4)               // Unlock
	buf.call(6, uintptr(n*4)) // SetCurrentLength
	if hr, _, _ := procMFSample.Call(uintptr(unsafe.Pointer(&smp))); int32(hr) < 0 || smp == nil {
		return hrErr("кусок", hr)
	}
	defer smp.release()
	smp.call(42, uintptr(unsafe.Pointer(buf)))         // AddBuffer
	smp.call(36, uintptr(e.frames*10_000_000/recRate)) // SetSampleTime
	smp.call(38, uintptr(int64(n)*10_000_000/recRate)) // SetSampleDuration
	e.frames += int64(n)
	if hr := e.wr.call(6, uintptr(e.stream), uintptr(unsafe.Pointer(smp))); int32(hr) < 0 { // WriteSample
		return hrErr("сжатие", hr)
	}
	return nil
}

// finish: готовый файл.
func (e *mp3Enc) finish() ([]byte, error) {
	defer e.free()
	if e.frames == 0 {
		return nil, errors.New("пустая запись")
	}
	if hr := e.wr.call(11); int32(hr) < 0 { // Finalize
		return nil, hrErr("конец MP3", hr)
	}
	var size uint64
	if hr := e.mem.call(5, 0, 2, uintptr(unsafe.Pointer(&size))); int32(hr) < 0 || size == 0 { // IStream::Seek(конец)
		return nil, hrErr("размер MP3", hr)
	}
	e.mem.call(5, 0, 0, 0)
	out := make([]byte, size)
	for got := 0; got < len(out); {
		var n uint32
		if hr := e.mem.call(3, uintptr(unsafe.Pointer(&out[got])), uintptr(min(len(out)-got, 1<<20)), uintptr(unsafe.Pointer(&n))); int32(hr) < 0 || n == 0 { // Read
			return nil, hrErr("чтение MP3", hr)
		}
		got += int(n)
	}
	runtime.KeepAlive(e)
	return out, nil
}

func (e *mp3Enc) free() {
	for _, o := range []**comObj{&e.wr, &e.bs, &e.mem} {
		if *o != nil {
			(*o).release()
			*o = nil
		}
	}
}
