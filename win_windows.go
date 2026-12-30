package main

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"
	"unsafe"
)

var (
	hidDLL   = syscall.NewLazyDLL("hid.dll")
	userDLL  = syscall.NewLazyDLL("user32.dll")
	setupDLL = syscall.NewLazyDLL("setupapi.dll")
	kernel   = syscall.NewLazyDLL("kernel32.dll")

	pMessageBox   = userDLL.NewProc("MessageBoxW")
	pGetHidGuid   = hidDLL.NewProc("HidD_GetHidGuid")
	pGetAttr      = hidDLL.NewProc("HidD_GetAttributes")
	pGetPreparsed = hidDLL.NewProc("HidD_GetPreparsedData")
	pFreePrepared = hidDLL.NewProc("HidD_FreePreparsedData")
	pGetFeature   = hidDLL.NewProc("HidD_GetFeature")
	pGetCaps      = hidDLL.NewProc("HidP_GetCaps")

	pGetClassDevs = setupDLL.NewProc("SetupDiGetClassDevsW")
	pEnumIfaces   = setupDLL.NewProc("SetupDiEnumDeviceInterfaces")
	pIfaceDetail  = setupDLL.NewProc("SetupDiGetDeviceInterfaceDetailW")
	pDestroyList  = setupDLL.NewProc("SetupDiDestroyDeviceInfoList")

	pVirtualQuery = kernel.NewProc("VirtualQueryEx")
	pReadMemory   = kernel.NewProc("ReadProcessMemory")
	pCreateMutex  = kernel.NewProc("CreateMutexW")
)

type ifaceData struct {
	size     uint32
	guid     syscall.GUID
	flags    uint32
	reserved uintptr
}

type hidAttr struct {
	size             uint32
	vid, pid, verNum uint16
}

type hidCaps struct {
	usage, usagePage, inLen, outLen, featLen uint16
	rest                                     [27]uint16
}

type memInfo struct {
	base, allocBase      uint64
	allocProtect, _      uint32
	size                 uint64
	state, protect, kind uint32
	_                    uint32
}

// Fail the build if any of these ever stop matching the Windows layouts.
var (
	_ = [1]int{}[unsafe.Sizeof(ifaceData{})-32]
	_ = [1]int{}[unsafe.Sizeof(hidCaps{})-64]
	_ = [1]int{}[unsafe.Sizeof(memInfo{})-48]
	_ = [1]int{}[unsafe.Sizeof(hidAttr{})-12]
)

// ---------- Controller ----------

var errNoPad = errors.New("no PS5 controller found")

type Pad struct {
	in, out       syscall.Handle
	inLen, outLen int
	bluetooth     bool
}

func openPath(path *uint16, access uint32) (syscall.Handle, error) {
	return syscall.CreateFile(path, access, syscall.FILE_SHARE_READ|syscall.FILE_SHARE_WRITE, nil, syscall.OPEN_EXISTING, 0, 0)
}

func openPad() (*Pad, error) {
	var guid syscall.GUID
	pGetHidGuid.Call(uintptr(unsafe.Pointer(&guid)))
	const present, ifaces = 0x02, 0x10
	set, _, _ := pGetClassDevs.Call(uintptr(unsafe.Pointer(&guid)), 0, 0, present|ifaces)
	if syscall.Handle(set) == syscall.InvalidHandle {
		return nil, fmt.Errorf("Windows would not list controllers")
	}
	defer pDestroyList.Call(set)

	why := errNoPad
	for i := 0; ; i++ {
		d := ifaceData{size: 32}
		ok, _, _ := pEnumIfaces.Call(set, 0, uintptr(unsafe.Pointer(&guid)), uintptr(i), uintptr(unsafe.Pointer(&d)))
		if ok == 0 {
			return nil, why
		}
		var need uint32
		pIfaceDetail.Call(set, uintptr(unsafe.Pointer(&d)), 0, 0, uintptr(unsafe.Pointer(&need)), 0)
		if need < 8 || need > 8192 {
			continue
		}
		buf := make([]uint64, need/8+2)
		*(*uint32)(unsafe.Pointer(&buf[0])) = 8
		ok, _, _ = pIfaceDetail.Call(set, uintptr(unsafe.Pointer(&d)), uintptr(unsafe.Pointer(&buf[0])), uintptr(need), 0, 0)
		if ok == 0 {
			continue
		}
		path := (*uint16)(unsafe.Add(unsafe.Pointer(&buf[0]), 4))

		q, err := openPath(path, 0)
		if err != nil {
			continue
		}
		a := hidAttr{size: 12}
		ok, _, _ = pGetAttr.Call(uintptr(q), uintptr(unsafe.Pointer(&a)))
		if ok == 0 || a.vid != 0x054C || (a.pid != 0x0CE6 && a.pid != 0x0DF2) {
			syscall.CloseHandle(q)
			continue
		}
		var caps hidCaps
		var prep uintptr
		if ok, _, _ = pGetPreparsed.Call(uintptr(q), uintptr(unsafe.Pointer(&prep))); ok != 0 {
			pGetCaps.Call(prep, uintptr(unsafe.Pointer(&caps)))
			pFreePrepared.Call(prep)
		}
		syscall.CloseHandle(q)
		if caps.usagePage != 1 || caps.usage != 5 || caps.inLen == 0 {
			continue
		}
		// Separate handles, so waiting for input never holds up an effect.
		in, err := openPath(path, syscall.GENERIC_READ)
		if err != nil {
			why = fmt.Errorf("found the controller but another program has locked it (%v)", err)
			continue
		}
		out, err := openPath(path, syscall.GENERIC_READ|syscall.GENERIC_WRITE)
		if err != nil {
			syscall.CloseHandle(in)
			why = fmt.Errorf("found the controller but another program has locked it (%v)", err)
			continue
		}
		p := &Pad{in, out, int(caps.inLen), int(caps.outLen), caps.inLen > 64}
		if p.bluetooth {
			// Over Bluetooth the controller starts in a basic mode. Reading
			// its calibration data switches it to the full one.
			f := make([]byte, max(int(caps.featLen), 41))
			f[0] = 0x05
			pGetFeature.Call(uintptr(out), uintptr(unsafe.Pointer(&f[0])), uintptr(len(f)))
		}
		return p, nil
	}
}

func (p *Pad) read(b []byte) (int, error) {
	var n uint32
	err := syscall.ReadFile(p.in, b[:p.inLen], &n, nil)
	return int(n), err
}

func (p *Pad) send(l, r Effect) error {
	b := buildReport(p.bluetooth, l, r)
	for len(b) < p.outLen {
		b = append(b, 0)
	}
	var n uint32
	return syscall.WriteFile(p.out, b, &n, nil)
}

func (p *Pad) close() {
	syscall.CloseHandle(p.in)
	syscall.CloseHandle(p.out)
}

// ---------- Game (read only) ----------

type Game struct {
	h   syscall.Handle
	pid uint32
}

func openGame() (*Game, error) {
	snap, err := syscall.CreateToolhelp32Snapshot(syscall.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return nil, err
	}
	defer syscall.CloseHandle(snap)
	var e syscall.ProcessEntry32
	e.Size = uint32(unsafe.Sizeof(e))
	for err = syscall.Process32First(snap, &e); err == nil; err = syscall.Process32Next(snap, &e) {
		name := strings.ToLower(syscall.UTF16ToString(e.ExeFile[:]))
		if name != "wreckfest_x64.exe" && name != "wreckfest.exe" {
			continue
		}
		// Ask only for permission to look, never to change anything.
		const vmRead, query = 0x0010, 0x0400
		h, err := syscall.OpenProcess(vmRead|query, false, e.ProcessID)
		if err != nil {
			return nil, fmt.Errorf("Wreckfest is running but Windows refused access (%v). If you run Wreckfest or Steam as administrator, run this as administrator too", err)
		}
		return &Game{h, e.ProcessID}, nil
	}
	return nil, nil
}

func (g *Game) read(addr uint64, b []byte) bool {
	n := g.readSome(addr, b)
	return n == len(b)
}

func (g *Game) readSome(addr uint64, b []byte) int {
	var n uintptr
	ok, _, _ := pReadMemory.Call(uintptr(g.h), uintptr(addr), uintptr(unsafe.Pointer(&b[0])), uintptr(len(b)), uintptr(unsafe.Pointer(&n)))
	if ok == 0 {
		return 0
	}
	return int(n)
}

func (g *Game) running() bool {
	var code uint32
	return syscall.GetExitCodeProcess(g.h, &code) == nil && code == 259
}

func (g *Game) regions() [][2]uint64 {
	var out [][2]uint64
	for addr := uint64(0x10000); addr < 0x7FFFFFFF0000; {
		var m memInfo
		n, _, _ := pVirtualQuery.Call(uintptr(g.h), uintptr(addr), uintptr(unsafe.Pointer(&m)), unsafe.Sizeof(m))
		if n == 0 || m.size == 0 {
			break
		}
		const commit, readWrite, private = 0x1000, 0x04, 0x20000
		// Plain read/write private memory only: skips code, files and
		// graphics memory, which is very slow to read.
		if m.state == commit && m.protect == readWrite && m.kind == private {
			out = append(out, [2]uint64{m.base, m.size})
		}
		addr = m.base + m.size
	}
	return out
}

func alreadyRunning() bool {
	p, _ := syscall.UTF16PtrFromString("Local\\WreckTriggersRunning")
	_, _, err := pCreateMutex.Call(0, 0, uintptr(unsafe.Pointer(p)))
	return err == syscall.Errno(183)
}

func messageBox(text string) {
	t, _ := syscall.UTF16PtrFromString(text)
	c, _ := syscall.UTF16PtrFromString("WreckTriggers")
	pMessageBox.Call(0, uintptr(unsafe.Pointer(t)), uintptr(unsafe.Pointer(c)), 0x40)
}

// openWindow shows the settings page in its own window using Edge or Chrome,
// or in the normal browser if neither is there. ended is signalled when that
// window's program exits.
func openWindow(url string, ended chan<- struct{}) {
	profile := filepath.Join(os.Getenv("LOCALAPPDATA"), "WreckTriggers", "window")
	for _, root := range []string{os.Getenv("ProgramFiles(x86)"), os.Getenv("ProgramFiles"), os.Getenv("LOCALAPPDATA")} {
		for _, app := range []string{`Microsoft\Edge\Application\msedge.exe`, `Google\Chrome\Application\chrome.exe`} {
			exe := filepath.Join(root, app)
			if _, err := os.Stat(exe); root == "" || err != nil {
				continue
			}
			cmd := exec.Command(exe, "--app="+url, "--user-data-dir="+profile, "--window-size=620,900",
				"--no-first-run", "--no-default-browser-check", "--disable-extensions", "--disable-sync")
			if cmd.Start() != nil {
				continue
			}
			go func() {
				began := time.Now()
				cmd.Wait()
				// A quick exit only means it handed over to another process.
				if time.Since(began) > 10*time.Second {
					ended <- struct{}{}
				}
			}()
			return
		}
	}
	openBrowser(url)
}

func openBrowser(url string) {
	exec.Command("rundll32", "url.dll,FileProtocolHandler", url).Start()
}
