package voice

import (
	"context"
	"encoding/binary"
	"fmt"
	"hash/crc32"
	"os"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

func crcZip(data []byte) uint32 { return crc32.ChecksumIEEE(data) }

type waveHeader struct {
	Data             uintptr
	Length, Recorded uint32
	User             uintptr
	Flags, Loops     uint32
	Next, Reserved   uintptr
}
type waveFormat struct {
	Tag, Channels           uint16
	Rate, BytesPerSecond    uint32
	BlockAlign, Bits, Extra uint16
}

// Windows' audio mapper captures PCM only; all recognition is neural and runs
// in the managed Moonshine child process. No speech packs or Python are needed.
func captureSpeech(ctx context.Context, fixture string) (<-chan []float32, <-chan error, error) {
	chunks, failures := make(chan []float32, 100), make(chan error, 1)
	if fixture != "" {
		bytes, err := os.ReadFile(fixture)
		if err != nil {
			return nil, nil, err
		}
		pcm, err := fixturePCM(bytes)
		if err != nil {
			return nil, nil, err
		}
		go func() {
			defer close(chunks)
			for len(pcm) > 0 {
				n := min(1600, len(pcm))
				chunk := pcm[:n]
				pcm = pcm[n:]
				select {
				case chunks <- chunk:
				case <-ctx.Done():
					return
				}
			}
		}()
		return chunks, failures, nil
	}
	dll := windows.NewLazySystemDLL("winmm.dll")
	open, prepare, add := dll.NewProc("waveInOpen"), dll.NewProc("waveInPrepareHeader"), dll.NewProc("waveInAddBuffer")
	start, reset, unprepare, closeDevice := dll.NewProc("waveInStart"), dll.NewProc("waveInReset"), dll.NewProc("waveInUnprepareHeader"), dll.NewProc("waveInClose")
	format := waveFormat{Tag: 1, Channels: 1, Rate: 16000, BytesPerSecond: 32000, BlockAlign: 2, Bits: 16}
	var device uintptr
	result, _, _ := open.Call(uintptr(unsafe.Pointer(&device)), 0xffffffff, uintptr(unsafe.Pointer(&format)), 0, 0, 0)
	if result != 0 {
		return nil, nil, fmt.Errorf("open default microphone (%d); check microphone access and the Windows input device", result)
	}
	var headers []uintptr
	var buffers []uintptr
	cleanup := func() {
		reset.Call(device)
		for _, header := range headers {
			unprepare.Call(device, header, unsafe.Sizeof(waveHeader{}))
		}
		closeDevice.Call(device)
		for _, pointer := range append(headers, buffers...) {
			windows.LocalFree(windows.Handle(pointer))
		}
	}
	for range 8 {
		data, err := windows.LocalAlloc(windows.LMEM_FIXED, 3200)
		if err != nil {
			cleanup()
			return nil, nil, err
		}
		buffers = append(buffers, data)
		header, err := windows.LocalAlloc(windows.LMEM_FIXED, uint32(unsafe.Sizeof(waveHeader{})))
		if err != nil {
			cleanup()
			return nil, nil, err
		}
		headers = append(headers, header)
		h := (*waveHeader)(unsafe.Pointer(header))
		*h = waveHeader{Data: data, Length: 3200}
		result, _, _ := prepare.Call(device, header, unsafe.Sizeof(waveHeader{}))
		if result == 0 {
			result, _, _ = add.Call(device, header, unsafe.Sizeof(waveHeader{}))
		}
		if result != 0 {
			cleanup()
			return nil, nil, fmt.Errorf("prepare microphone buffer: %d", result)
		}
	}
	result, _, _ = start.Call(device)
	if result != 0 {
		cleanup()
		return nil, nil, fmt.Errorf("start microphone: %d", result)
	}
	go func() {
		defer close(chunks)
		defer cleanup()
		ticker := time.NewTicker(20 * time.Millisecond)
		defer ticker.Stop()
		next := 0
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				for range len(headers) {
					header := headers[next]
					h := (*waveHeader)(unsafe.Pointer(header))
					if h.Flags&1 == 0 {
						break
					} // WHDR_DONE
					pcm := unsafe.Slice((*int16)(unsafe.Pointer(h.Data)), int(h.Recorded/2))
					chunk := make([]float32, len(pcm))
					for i, value := range pcm {
						chunk[i] = float32(value) / 32768
					}
					select {
					case chunks <- chunk:
					default:
						failures <- fmt.Errorf("speech processing fell behind; choose a smaller local model")
						return
					}
					h.Recorded = 0
					result, _, _ := add.Call(device, header, unsafe.Sizeof(waveHeader{}))
					if result != 0 {
						failures <- fmt.Errorf("microphone buffer stopped: %d", result)
						return
					}
					next = (next + 1) % len(headers)
				}
			}
		}
	}()
	return chunks, failures, nil
}

func fixturePCM(bytes []byte) ([]float32, error) {
	if len(bytes) < 12 || string(bytes[:4]) != "RIFF" || string(bytes[8:12]) != "WAVE" {
		return nil, fmt.Errorf("fixture must be a PCM WAV")
	}
	valid := false
	for at := 12; at+8 <= len(bytes); {
		name := string(bytes[at : at+4])
		size := int(binary.LittleEndian.Uint32(bytes[at+4:]))
		at += 8
		if size > len(bytes)-at {
			return nil, fmt.Errorf("truncated WAV fixture")
		}
		if name == "fmt " && size >= 16 {
			b := bytes[at : at+size]
			valid = binary.LittleEndian.Uint16(b) == 1 && binary.LittleEndian.Uint16(b[2:]) == 1 && binary.LittleEndian.Uint32(b[4:]) == 16000 && binary.LittleEndian.Uint16(b[14:]) == 16
		}
		if name == "data" && valid {
			pcm := make([]float32, size/2)
			for i := range pcm {
				pcm[i] = float32(int16(binary.LittleEndian.Uint16(bytes[at+i*2:]))) / 32768
			}
			return pcm, nil
		}
		at += size + (size & 1)
	}
	return nil, fmt.Errorf("fixture must be 16 kHz mono 16-bit PCM")
}
