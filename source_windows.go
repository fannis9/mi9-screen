package main

import (
	"bytes"
	"context"
	"fmt"
	"image"
	"image/jpeg"
	"os/exec"
	"runtime"
	"syscall"
	"time"
	"unsafe"
)

var u = syscall.NewLazyDLL("user32.dll")
var g = syscall.NewLazyDLL("gdi32.dll")

type rect struct{ Left, Top, Right, Bottom int32 }
type mon struct {
	Size         uint32
	Bounds, Work rect
	Flags        uint32
	Device       [32]uint16
}
type point struct{ x, y int32 }
type bitmap struct {
	Size          uint32
	Width, Height int32
	Planes, Bits  uint16
	Rest          [6]uint32
}

func init()              { u.NewProc("SetProcessDPIAware").Call() }
func openURL(url string) { exec.Command("rundll32.exe", "url.dll,FileProtocolHandler", url).Run() }

var enumProc = syscall.NewCallback(func(handle, dc, rc uintptr, list *[]display) uintptr {
	m := mon{}
	m.Size = uint32(unsafe.Sizeof(m))
	if ok, _, _ := u.NewProc("GetMonitorInfoW").Call(handle, uintptr(unsafe.Pointer(&m))); ok != 0 {
		r := m.Bounds
		w, h := int(r.Right-r.Left), int(r.Bottom-r.Top)
		kind := "扩展屏"
		if m.Flags&1 != 0 {
			kind = "主屏镜像"
		}
		name := fmt.Sprintf("%s · %s · %d × %d", kind, syscall.UTF16ToString(m.Device[:]), w, h)
		*list = append(*list, display{name, int(r.Left), int(r.Top), w, h, m.Flags&1 != 0})
	}
	return 1
})

func displays() []display {
	var list []display
	u.NewProc("EnumDisplayMonitors").Call(0, 0, enumProc, uintptr(unsafe.Pointer(&list)))
	runtime.KeepAlive(&list)
	return list
}
func source(ctx context.Context, s *session) error {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	d := s.d
	go s.dispatch(ctx, func(e gesture) error { return inject(d, e) })
	dc, _, _ := u.NewProc("GetDC").Call(0)
	if dc == 0 {
		return fmt.Errorf("无法访问桌面")
	}
	defer u.NewProc("ReleaseDC").Call(0, dc)
	mem, _, _ := g.NewProc("CreateCompatibleDC").Call(dc)
	if mem == 0 {
		return fmt.Errorf("无法创建采集缓冲区")
	}
	defer g.NewProc("DeleteDC").Call(mem)
	g.NewProc("SetStretchBltMode").Call(mem, 3)
	blt := g.NewProc("StretchBlt")
	flush := g.NewProc("GdiFlush")
	cursor := u.NewProc("GetCursorPos")
	go func() {
		t := time.NewTicker(time.Second / 90)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
				var p point
				ok, _, _ := cursor.Call(uintptr(unsafe.Pointer(&p)))
				if ok != 0 {
					s.move(int(p.x)-d.X, int(p.y)-d.Y)
				}
			}
		}
	}()
	sharp := s.video.Load()
	for {
		limit := 1248
		if sharp {
			limit = 1920
			if d.W == 2340 && d.H == 1080 {
				limit = 2340
			}
		}
		scale := min(1.0, float64(limit)/float64(max(d.W, d.H)))
		w, h := max(1, int(float64(d.W)*scale)), max(1, int(float64(d.H)*scale))
		if s.video.Load() {
			w -= w % 2
			h -= h % 2
		}
		bi := bitmap{Size: 40, Width: int32(w), Height: -int32(h), Planes: 1, Bits: 32}
		var raw unsafe.Pointer
		bmp, _, _ := g.NewProc("CreateDIBSection").Call(dc, uintptr(unsafe.Pointer(&bi)), 0, uintptr(unsafe.Pointer(&raw)), 0, 0)
		if bmp == 0 || raw == nil {
			return fmt.Errorf("无法创建位图")
		}
		old, _, _ := g.NewProc("SelectObject").Call(mem, bmp)
		err := func() error {
			defer g.NewProc("DeleteObject").Call(bmp)
			defer g.NewProc("SelectObject").Call(mem, old)
			t := time.NewTicker(time.Second / 30)
			defer t.Stop()
			src := unsafe.Slice((*byte)(raw), w*h*4)
			subctx, end := context.WithCancel(ctx)
			defer end()
			var avc chan []byte
			if s.video.Load() {
				avc = ffmpegVideo(subctx, s, w, h)
			}
			pic := image.NewRGBA(image.Rect(0, 0, w, h))
			q := 76
			if sharp {
				q = 88
			}
			for {
				select {
				case <-ctx.Done():
					return ctx.Err()
				case sharp = <-s.mode:
					return nil
				case <-t.C:
					valid := false
					for _, m := range displays() {
						if m == d {
							valid = true
						}
					}
					if !valid {
						return fmt.Errorf("显示器布局已变更，请重新选择")
					}
					ok, _, _ := blt.Call(mem, 0, 0, uintptr(w), uintptr(h), dc, uintptr(d.X), uintptr(d.Y), uintptr(d.W), uintptr(d.H), 0x00CC0020|0x40000000)
					if ok == 0 {
						return fmt.Errorf("Windows 桌面暂不可用")
					}
					flush.Call()
					if s.video.Load() && avc != nil {
						if len(avc) == 0 {
							select {
							case avc <- append([]byte(nil), src...):
							default:
							}
						}
						continue
					}
					for i := 0; i < len(src); i += 4 {
						pic.Pix[i], pic.Pix[i+1], pic.Pix[i+2], pic.Pix[i+3] = src[i+2], src[i+1], src[i], 255
					}
					var out bytes.Buffer
					if e := jpeg.Encode(&out, pic, &jpeg.Options{Quality: q}); e != nil {
						return e
					}
					s.send(out.Bytes())
				}
			}
		}()
		if err != nil {
			return err
		}
	}
}

// INPUT with the MOUSEINPUT union, 64-bit Windows ABI.
type mouseInput struct {
	Kind, Pad         uint32
	X, Y              int32
	Data, Flags, Time uint32
	Extra             uintptr
}

var sendInput = u.NewProc("SendInput")
var metric = u.NewProc("GetSystemMetrics")

func inject(d display, e gesture) error {
	var batch []mouseInput
	add := func(f uint32) { batch = append(batch, mouseInput{Flags: f}) }
	if e.Op != "cancel" {
		valid := false
		for _, m := range displays() {
			if m == d {
				valid = true
			}
		}
		if !valid {
			return fmt.Errorf("display changed")
		}
		coord := func(pos, origin, size int) int32 {
			a, _, _ := metric.Call(uintptr(origin))
			b, _, _ := metric.Call(uintptr(size))
			return int32((2*int64(pos-int(int32(a))) + 1) * 32768 / max(1, int64(b)))
		}
		batch = append(batch, mouseInput{X: coord(d.X+e.X, 76, 78), Y: coord(d.Y+e.Y, 77, 79), Flags: 0xC001})
	}
	switch e.Op {
	case "tap":
		add(2)
		add(4)
	case "right":
		add(8)
		add(16)
	case "down":
		add(2)
	case "up", "cancel":
		add(4)
	case "scroll":
		batch = append(batch, mouseInput{Flags: 0x800, Data: uint32(-120 * e.N)})
	}
	sent, _, err := sendInput.Call(uintptr(len(batch)), uintptr(unsafe.Pointer(&batch[0])), unsafe.Sizeof(mouseInput{}))
	if int(sent) != len(batch) {
		return err
	}
	return nil
}
