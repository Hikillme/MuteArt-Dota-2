//go:build windows

package main

// Тонкие обёртки над WinAPI: ввод мыши/клавиатуры, фокус окна Dota 2,
// раскладка клавиатуры для чтения текста из чата. В процесс игры ничего не внедряется.

import (
	"math"
	"strings"
	"syscall"
	"unicode/utf16"
	"unsafe"
)

const (
	inputMouse    = 0
	inputKeyboard = 1

	mouseMove        = 0x0001
	mouseLeftDown    = 0x0002
	mouseLeftUp      = 0x0004
	mouseRightDown   = 0x0008
	mouseRightUp     = 0x0010
	mouseMoveNoCoal  = 0x2000
	mouseVirtualDesk = 0x4000
	mouseAbsolute    = 0x8000

	keyExtended = 0x0001
	keyUp       = 0x0002
	keyScanCode = 0x0008

	vkShift     = 0x10
	vkControl   = 0x11
	vkMenu      = 0x12
	vkEnter     = 0x0D
	vkBackspace = 0x08
	vkSpace     = 0x20
	vkEscape    = 0x1B
	vkF2        = 0x71
	vkF3        = 0x72
	vkF4        = 0x73
	vkF6        = 0x75
	vkF7        = 0x76
	vkF8        = 0x77
	vkF9        = 0x78

	smCXScreen        = 0
	smCYScreen        = 1
	smXVirtualScreen  = 76
	smYVirtualScreen  = 77
	smCXVirtualScreen = 78
	smCYVirtualScreen = 79

	processQueryLimitedInformation = 0x1000
)

type point struct{ X, Y int32 }

type winRect struct{ Left, Top, Right, Bottom int32 }

// INPUT для 64-битной Windows: 4 байта type + 4 выравнивания + 32 байта объединения.
type mouseInput struct {
	Dx, Dy    int32
	MouseData uint32
	Flags     uint32
	Time      uint32
	_         uint32
	Extra     uintptr
}

type keyboardInput struct {
	Vk, Scan uint16
	Flags    uint32
	Time     uint32
	_        uint32
	Extra    uintptr
}

type inputMouseStruct struct {
	Type uint32
	_    uint32
	Mi   mouseInput
}

type inputKeyboardStruct struct {
	Type uint32
	_    uint32
	Ki   keyboardInput
	_    [8]byte
}

var (
	user32   = syscall.NewLazyDLL("user32.dll")
	kernel32 = syscall.NewLazyDLL("kernel32.dll")
	winmm    = syscall.NewLazyDLL("winmm.dll")

	procSendInput                 = user32.NewProc("SendInput")
	procGetSystemMetrics          = user32.NewProc("GetSystemMetrics")
	procGetForegroundWindow       = user32.NewProc("GetForegroundWindow")
	procGetWindowThreadProcessId  = user32.NewProc("GetWindowThreadProcessId")
	procGetAsyncKeyState          = user32.NewProc("GetAsyncKeyState")
	procGetKeyboardLayout         = user32.NewProc("GetKeyboardLayout")
	procMapVirtualKeyExW          = user32.NewProc("MapVirtualKeyExW")
	procToUnicodeEx               = user32.NewProc("ToUnicodeEx")
	procGetCursorPos              = user32.NewProc("GetCursorPos")
	procSetCursorPos              = user32.NewProc("SetCursorPos")
	procGetClientRect             = user32.NewProc("GetClientRect")
	procClientToScreen            = user32.NewProc("ClientToScreen")
	procSetProcessDPIAware        = user32.NewProc("SetProcessDPIAware")
	procSetProcessDpiAwarenessCtx = user32.NewProc("SetProcessDpiAwarenessContext")

	procOpenProcess                = kernel32.NewProc("OpenProcess")
	procQueryFullProcessImageNameW = kernel32.NewProc("QueryFullProcessImageNameW")
	procCloseHandle                = kernel32.NewProc("CloseHandle")
	procSetConsoleOutputCP         = kernel32.NewProc("SetConsoleOutputCP")
	procSetConsoleCP               = kernel32.NewProc("SetConsoleCP")

	procTimeBeginPeriod = winmm.NewProc("timeBeginPeriod")
	procTimeEndPeriod   = winmm.NewProc("timeEndPeriod")
)

func getSystemMetrics(i int) int {
	r, _, _ := procGetSystemMetrics.Call(uintptr(i))
	return int(int32(r))
}

func enableDPIAwareness() {
	if procSetProcessDpiAwarenessCtx.Find() == nil {
		// DPI_AWARENESS_CONTEXT_PER_MONITOR_AWARE_V2 = -4
		procSetProcessDpiAwarenessCtx.Call(^uintptr(3))
		return
	}
	procSetProcessDPIAware.Call()
}

// ---------------------------------------------------------------- мышь

type mouse struct {
	vx, vy, vw, vh int
	lastX, lastY   int
}

func newMouse() *mouse {
	m := &mouse{
		vx: getSystemMetrics(smXVirtualScreen), vy: getSystemMetrics(smYVirtualScreen),
		vw: getSystemMetrics(smCXVirtualScreen), vh: getSystemMetrics(smCYVirtualScreen),
		lastX: math.MinInt32, lastY: math.MinInt32,
	}
	if m.vw <= 0 || m.vh <= 0 {
		m.vx, m.vy = 0, 0
		m.vw, m.vh = getSystemMetrics(smCXScreen), getSystemMetrics(smCYScreen)
	}
	return m
}

func sendMouse(mi mouseInput) {
	in := inputMouseStruct{Type: inputMouse, Mi: mi}
	procSendInput.Call(1, uintptr(unsafe.Pointer(&in)), unsafe.Sizeof(in))
}

// Move — абсолютное перемещение курсора; одинаковые пиксели подряд не отправляются.
func (m *mouse) Move(x, y float64, force bool) {
	ix, iy := int(math.Round(x)), int(math.Round(y))
	if !force && ix == m.lastX && iy == m.lastY {
		return
	}
	m.lastX, m.lastY = ix, iy
	nx := int32((float64(ix-m.vx) + 0.5) * 65536.0 / float64(m.vw))
	ny := int32((float64(iy-m.vy) + 0.5) * 65536.0 / float64(m.vh))
	sendMouse(mouseInput{Dx: nx, Dy: ny, Flags: mouseMove | mouseAbsolute | mouseVirtualDesk | mouseMoveNoCoal})
}

func (m *mouse) Button(right, down bool) {
	var f uint32
	switch {
	case right && down:
		f = mouseRightDown
	case right:
		f = mouseRightUp
	case down:
		f = mouseLeftDown
	default:
		f = mouseLeftUp
	}
	sendMouse(mouseInput{Flags: f})
}

// ---------------------------------------------------------------- клавиатура

// sendKey отправляет клавишу скан-кодом — игры читают именно его.
func sendKey(vk uint16, up bool) {
	scan, _, _ := procMapVirtualKeyExW.Call(uintptr(vk), 0, 0)
	f := uint32(keyScanCode)
	if up {
		f |= keyUp
	}
	in := inputKeyboardStruct{Type: inputKeyboard, Ki: keyboardInput{Vk: vk, Scan: uint16(scan), Flags: f}}
	procSendInput.Call(1, uintptr(unsafe.Pointer(&in)), unsafe.Sizeof(in))
}

func asyncKeyState(vk int) (down, pressedSinceLast bool) {
	r, _, _ := procGetAsyncKeyState.Call(uintptr(vk))
	s := uint16(r & 0xffff)
	return s&0x8000 != 0, s&0x0001 != 0
}

func asyncKeyDown(vk int) bool {
	d, _ := asyncKeyState(vk)
	return d
}

// keyPressed — фронт нажатия: обычный (вверх→вниз) или быстрое нажатие между опросами.
func keyPressed(vk int, prevDown bool) (down, pressed bool) {
	down, since := asyncKeyState(vk)
	return down, since || (down && !prevDown)
}

func cursorPos() (int, int, bool) {
	var p point
	ok, _, _ := procGetCursorPos.Call(uintptr(unsafe.Pointer(&p)))
	return int(p.X), int(p.Y), ok != 0
}

func setCursorPos(x, y int) {
	procSetCursorPos.Call(uintptr(int32(x)), uintptr(int32(y)))
}

// vkToChar переводит клавишу в символ по раскладке активного окна (RU/EN).
// Флаг 4 у ToUnicodeEx — не менять состояние «мёртвых» клавиш системы.
func vkToChar(vk int, hwnd uintptr) string {
	var state [256]byte
	if asyncKeyDown(vkShift) {
		state[vkShift] = 0x80
	}
	tid, _, _ := procGetWindowThreadProcessId.Call(hwnd, 0)
	layout, _, _ := procGetKeyboardLayout.Call(tid)
	scan, _, _ := procMapVirtualKeyExW.Call(uintptr(vk), 0, layout)
	var buf [8]uint16
	n, _, _ := procToUnicodeEx.Call(uintptr(vk), scan, uintptr(unsafe.Pointer(&state[0])),
		uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)), 4, layout)
	if int32(n) <= 0 {
		return ""
	}
	return string(utf16.Decode(buf[:int32(n)]))
}

// ---------------------------------------------------------------- окно Dota 2

func processNameOf(hwnd uintptr) string {
	var pid uint32
	procGetWindowThreadProcessId.Call(hwnd, uintptr(unsafe.Pointer(&pid)))
	if pid == 0 {
		return ""
	}
	h, _, _ := procOpenProcess.Call(processQueryLimitedInformation, 0, uintptr(pid))
	if h == 0 {
		return ""
	}
	defer procCloseHandle.Call(h)
	buf := make([]uint16, 1024)
	size := uint32(len(buf))
	ok, _, _ := procQueryFullProcessImageNameW.Call(h, 0, uintptr(unsafe.Pointer(&buf[0])), uintptr(unsafe.Pointer(&size)))
	if ok == 0 || size == 0 {
		return ""
	}
	full := strings.ReplaceAll(syscall.UTF16ToString(buf[:size]), "/", `\`)
	if i := strings.LastIndex(full, `\`); i >= 0 {
		full = full[i+1:]
	}
	return strings.ToLower(full)
}

// dotaFocus кэширует проверку по HWND: имя процесса узнаётся только при смене окна.
type dotaFocus struct {
	hwnd   uintptr
	isDota bool
}

func (f *dotaFocus) Check() (uintptr, bool) {
	h, _, _ := procGetForegroundWindow.Call()
	if h == 0 {
		f.hwnd, f.isDota = 0, false
		return 0, false
	}
	if h != f.hwnd {
		f.hwnd = h
		f.isDota = processNameOf(h) == "dota2.exe"
	}
	return h, f.isDota
}

// clientRectOnScreen — клиентская область окна в экранных координатах.
func clientRectOnScreen(hwnd uintptr) (Rect, bool) {
	var r winRect
	if ok, _, _ := procGetClientRect.Call(hwnd, uintptr(unsafe.Pointer(&r))); ok == 0 {
		return Rect{}, false
	}
	p := point{0, 0}
	if ok, _, _ := procClientToScreen.Call(hwnd, uintptr(unsafe.Pointer(&p))); ok == 0 {
		return Rect{}, false
	}
	w, h := int(r.Right-r.Left), int(r.Bottom-r.Top)
	if w <= 0 || h <= 0 {
		return Rect{}, false
	}
	return Rect{X: int(p.X), Y: int(p.Y), W: w, H: h}, true
}

func timeBeginPeriod1() { procTimeBeginPeriod.Call(1) }
func timeEndPeriod1()   { procTimeEndPeriod.Call(1) }

func setConsoleUTF8() {
	procSetConsoleOutputCP.Call(65001)
	procSetConsoleCP.Call(65001)
}
