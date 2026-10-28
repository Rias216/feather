package voice

import (
	"archive/zip"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

const runtimeWheel = "https://files.pythonhosted.org/packages/ea/05/ad3457baa56170a13829c98327598a4d99d6cd4bdff8ae59df4c47ebdd11/moonshine_voice-0.1.5-py3-none-win_amd64.whl"
const runtimeSHA = "7fc9a84e827360ddb85c2735f44a1502c5575c27dcb476a2555646cd20a70e9d"

func speechCache() (string, error) {
	root, err := os.UserCacheDir()
	if override := os.Getenv("FEATHER_VOICE_CACHE"); override != "" {
		root, err = override, nil
	}
	return filepath.Join(root, "feather", "voice", "moonshine-0.1.5"), err
}

func ensureMoonshine(ctx context.Context, emit func(SpeechEvent)) (string, error) {
	if runtime.GOARCH != "amd64" {
		return "", fmt.Errorf("managed speech currently supports Windows x64; select a speech adapter on this architecture")
	}
	root, err := speechCache()
	if err != nil {
		return "", err
	}
	wheel := filepath.Join(root, "runtime.whl")
	emit(SpeechEvent{Type: "preparing", Text: "Preparing local speech recognition…"})
	if err = downloadAsset(ctx, runtimeWheel, wheel, "sha256", runtimeSHA, 16542073, func(n int64) {
		emit(SpeechEvent{Type: "preparing", Text: fmt.Sprintf("Downloading speech runtime · %d%%", n*100/16542073)})
	}); err != nil {
		return "", err
	}
	archive, err := zip.OpenReader(wheel)
	if err != nil {
		return "", err
	}
	defer archive.Close()
	for _, file := range archive.File {
		name := ""
		if file.Name == "moonshine_voice/moonshine.dll" || file.Name == "moonshine_voice/onnxruntime.dll" {
			name = filepath.Base(file.Name)
		}
		if strings.Contains(file.Name, ".dist-info/licenses/") && !file.FileInfo().IsDir() {
			name = "LICENSE-" + filepath.Base(file.Name)
		}
		if name == "" {
			continue
		}
		path := filepath.Join(root, name)
		// Zip CRC checks validate the pinned archive's unpacked DLLs too.
		if info, e := os.Stat(path); e == nil && info.Size() == int64(file.UncompressedSize64) {
			if bytes, e := os.ReadFile(path); e == nil && crcZip(bytes) == file.CRC32 {
				continue
			}
		}
		input, e := file.Open()
		if e != nil {
			return "", e
		}
		output, e := os.CreateTemp(root, ".runtime-*.tmp")
		if e != nil {
			input.Close()
			return "", e
		}
		_, e = io.Copy(output, io.LimitReader(input, 200<<20))
		input.Close()
		closeErr := output.Close()
		if e == nil {
			e = closeErr
		}
		if e == nil {
			e = os.Rename(output.Name(), path)
		}
		os.Remove(output.Name())
		if e != nil {
			return "", e
		}
	}
	return root, nil
}

type speechOption struct{ Name, Value uintptr }
type nativeLine struct {
	Text, Audio                                      uintptr
	AudioCount                                       uint64
	Start, Duration                                  float32
	ID                                               uint64
	Complete, Updated, New, Changed, SpeakersChanged int8
	_                                                [3]byte
	Speakers                                         uintptr
	SpeakerCount                                     uint64
	Latency                                          uint32
	_                                                uint32
	Words                                            uintptr
	WordCount                                        uint64
}
type nativeTranscript struct {
	Lines uintptr
	Count uint64
}
type moonshine struct {
	library windows.Handle
	procs   map[string]uintptr
	handle  int32
}

func loadMoonshine(root string) (*moonshine, error) {
	library, err := windows.LoadLibraryEx(filepath.Join(root, "moonshine.dll"), 0, windows.LOAD_LIBRARY_SEARCH_DLL_LOAD_DIR|windows.LOAD_LIBRARY_SEARCH_SYSTEM32)
	if err != nil {
		return nil, fmt.Errorf("load local speech runtime: %w", err)
	}
	m := &moonshine{library: library, procs: map[string]uintptr{}, handle: -1}
	for _, name := range []string{"moonshine_get_version", "moonshine_error_to_string", "moonshine_get_stt_dependencies", "moonshine_free_buffer", "moonshine_load_transcriber_from_files", "moonshine_free_transcriber", "moonshine_create_stream", "moonshine_free_stream", "moonshine_start_stream", "moonshine_stop_stream", "moonshine_transcribe_add_audio_to_stream", "moonshine_transcribe_stream"} {
		address, e := windows.GetProcAddress(library, name)
		if e != nil {
			m.close()
			return nil, e
		}
		m.procs[name] = address
	}
	version := m.call("moonshine_get_version")
	if version < 30000 || version >= 40000 || unsafe.Sizeof(nativeLine{}) != 88 {
		m.close()
		return nil, fmt.Errorf("local speech runtime ABI is incompatible")
	}
	return m, nil
}

func (m *moonshine) call(name string, args ...uintptr) int32 {
	result, _, _ := syscall.SyscallN(m.procs[name], args...)
	return int32(result)
}
func (m *moonshine) check(code int32) error {
	if code >= 0 {
		return nil
	}
	pointer, _, _ := syscall.SyscallN(m.procs["moonshine_error_to_string"], uintptr(code))
	return fmt.Errorf("local speech: %s (%d)", nativeString(pointer), code)
}
func (m *moonshine) close() {
	if m.handle >= 0 {
		m.call("moonshine_free_transcriber", uintptr(m.handle))
		m.handle = -1
	}
	if m.library != 0 {
		windows.FreeLibrary(m.library)
		m.library = 0
	}
}
func nativeString(pointer uintptr) string {
	if pointer == 0 {
		return ""
	}
	bytes := unsafe.Slice((*byte)(unsafe.Pointer(pointer)), 1<<20)
	for i, c := range bytes {
		if c == 0 {
			return string(bytes[:i])
		}
	}
	return ""
}
func withSpeechOptions(values map[string]string, fn func(uintptr, uintptr) int32) int32 {
	var options []speechOption
	var buffers [][]byte
	for name, value := range values {
		n, _ := syscall.ByteSliceFromString(name)
		v, _ := syscall.ByteSliceFromString(value)
		buffers = append(buffers, n, v)
		options = append(options, speechOption{uintptr(unsafe.Pointer(&n[0])), uintptr(unsafe.Pointer(&v[0]))})
	}
	var pointer uintptr
	if len(options) > 0 {
		pointer = uintptr(unsafe.Pointer(&options[0]))
	}
	result := fn(pointer, uintptr(len(options)))
	runtime.KeepAlive(buffers)
	runtime.KeepAlive(options)
	return result
}

func (m *moonshine) model(ctx context.Context, root, model, language string, emit func(SpeechEvent)) (string, int, error) {
	arch := map[string]int{"moonshine-tiny": 2, "moonshine-small": 4, "moonshine-medium": 5}[model]
	if arch == 0 {
		return "", 0, fmt.Errorf("choose a supported local speech model in Settings")
	}
	if language == "" {
		language = "en"
	}
	language = strings.ToLower(strings.Split(language, "-")[0])
	lang, err := syscall.BytePtrFromString(language)
	if err != nil {
		return "", 0, err
	}
	var pointer uintptr
	code := withSpeechOptions(map[string]string{"model_arch": strconv.Itoa(arch)}, func(options, count uintptr) int32 {
		return m.call("moonshine_get_stt_dependencies", uintptr(unsafe.Pointer(lang)), options, count, uintptr(unsafe.Pointer(&pointer)))
	})
	if err := m.check(code); err != nil {
		return "", 0, fmt.Errorf("speech model/language unavailable: %w", err)
	}
	defer m.call("moonshine_free_buffer", pointer)
	var manifest struct {
		Groups []struct {
			BaseURL string `json:"base_url"`
			Files   []struct {
				Name, URL    string
				Size         int64
				Checksum     string
				ChecksumType string `json:"checksum_type"`
			}
		}
	}
	if err := json.Unmarshal([]byte(nativeString(pointer)), &manifest); err != nil {
		return "", 0, err
	}
	if len(manifest.Groups) != 1 {
		return "", 0, fmt.Errorf("speech manifest has no model")
	}
	group := manifest.Groups[0]
	path := filepath.Join(root, model+"-"+language)
	var total, done int64
	for _, file := range group.Files {
		total += file.Size
	}
	for _, file := range group.Files {
		if filepath.Base(file.Name) != file.Name || !strings.HasPrefix(file.URL, "https://download.moonshine.ai/") {
			return "", 0, fmt.Errorf("invalid speech asset path")
		}
		if err := downloadAsset(ctx, file.URL, filepath.Join(path, file.Name), file.ChecksumType, file.Checksum, file.Size, func(n int64) {
			percent := int64(0)
			if total > 0 {
				percent = (done + n) * 100 / total
			}
			emit(SpeechEvent{Type: "preparing", Text: fmt.Sprintf("Downloading %s · %d%%", model, percent)})
		}); err != nil {
			return "", 0, err
		}
		done += file.Size
	}
	return path, arch, nil
}

func managedSpeech(ctx context.Context, model, language, terms, wave string, emit func(SpeechEvent)) error {
	if model == "" {
		model = DefaultSpeechModel
	}
	setup, cancel := context.WithTimeout(ctx, 10*time.Minute)
	defer cancel()
	root, err := ensureMoonshine(setup, emit)
	if err != nil {
		return err
	}
	m, err := loadMoonshine(root)
	if err != nil {
		return err
	}
	defer m.close()
	path, arch, err := m.model(setup, root, model, language, emit)
	if err != nil {
		return err
	}
	emit(SpeechEvent{Type: "preparing", Text: "Loading local speech model…"})
	pathBytes, _ := syscall.BytePtrFromString(path)
	m.handle = withSpeechOptions(map[string]string{"keyterms": terms, "identify_speakers": "false"}, func(options, count uintptr) int32 {
		return m.call("moonshine_load_transcriber_from_files", uintptr(unsafe.Pointer(pathBytes)), uintptr(arch), options, count, 30000)
	})
	if err := m.check(m.handle); err != nil {
		return err
	}
	capture, stop := context.WithCancel(ctx)
	defer stop()
	audio, failures, err := captureSpeech(capture, wave)
	if err != nil {
		return err
	}
	stream := m.call("moonshine_create_stream", uintptr(m.handle), 0)
	if err := m.check(stream); err != nil {
		return err
	}
	defer func() { m.call("moonshine_free_stream", uintptr(m.handle), uintptr(stream)) }()
	if err := m.check(m.call("moonshine_start_stream", uintptr(m.handle), uintptr(stream))); err != nil {
		return err
	}
	emit(SpeechEvent{Type: "ready"})
	seen := map[uint64]bool{}
	partial := ""
	update := func(recycle bool) error {
		var transcript uintptr
		if err := m.check(m.call("moonshine_transcribe_stream", uintptr(m.handle), uintptr(stream), 0, uintptr(unsafe.Pointer(&transcript)))); err != nil {
			return err
		}
		if transcript == 0 {
			return nil
		}
		t := (*nativeTranscript)(unsafe.Pointer(transcript))
		if t.Count > 4096 {
			return fmt.Errorf("speech stream transcript limit exceeded; restart the microphone")
		}
		next := ""
		incomplete := false
		for _, line := range unsafe.Slice((*nativeLine)(unsafe.Pointer(t.Lines)), int(t.Count)) {
			text := strings.TrimSpace(nativeString(line.Text))
			if line.Complete != 0 {
				if !seen[line.ID] {
					seen[line.ID] = true
					if text != "" {
						emit(SpeechEvent{Type: "transcript", Text: text})
					}
				}
			} else {
				incomplete = true
				next = text
			}
		}
		if next != partial {
			partial = next
			emit(SpeechEvent{Type: "partial", Text: partial})
		}
		// Native transcripts retain completed lines and their audio. Start a new
		// stream at a silence boundary so long listening sessions stay bounded.
		if recycle && t.Count >= 128 && !incomplete {
			if err := m.check(m.call("moonshine_stop_stream", uintptr(m.handle), uintptr(stream))); err != nil {
				return err
			}
			m.call("moonshine_free_stream", uintptr(m.handle), uintptr(stream))
			stream = m.call("moonshine_create_stream", uintptr(m.handle), 0)
			if err := m.check(stream); err != nil {
				return err
			}
			if err := m.check(m.call("moonshine_start_stream", uintptr(m.handle), uintptr(stream))); err != nil {
				return err
			}
			seen = map[uint64]bool{}
		}
		return nil
	}
	var samples int
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case err := <-failures:
			if err != nil {
				return err
			}
		case chunk, ok := <-audio:
			if !ok {
				select {
				case err := <-failures:
					if err != nil {
						return err
					}
				default:
				}
				if ctx.Err() != nil {
					return ctx.Err()
				}
				if err := m.check(m.call("moonshine_stop_stream", uintptr(m.handle), uintptr(stream))); err != nil {
					return err
				}
				return update(false)
			}
			if len(chunk) == 0 {
				continue
			}
			code := m.call("moonshine_transcribe_add_audio_to_stream", uintptr(m.handle), uintptr(stream), uintptr(unsafe.Pointer(&chunk[0])), uintptr(len(chunk)), 16000, 0)
			runtime.KeepAlive(chunk)
			if err := m.check(code); err != nil {
				return err
			}
			samples += len(chunk)
			if samples >= 6400 {
				samples = 0
				if err := update(true); err != nil {
					return err
				}
			}
		}
	}
}
