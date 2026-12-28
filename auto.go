package main

import (
	"context"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"sync/atomic"
	"time"
)

// Automation is opt-in per desktop account. No phone, link or session secret
// is supplied in the executable or release archive.
var auto struct {
	serial     string
	paused     atomic.Bool
	held       atomic.Bool
	generation atomic.Uint64
	usbOnly    bool
}
var validID = regexp.MustCompile("^[A-Za-z0-9_-]{4,100}$")

func configFile() string {
	dir, err := os.UserConfigDir()
	if err != nil {
		return ""
	}
	return filepath.Join(dir, "Mi9Screen", "phone")
}
func bindPhone() error {
	id := adb("-d", "get-serialno")
	if !validID.MatchString(id) || id == "unknown" || id != device() {
		return fmt.Errorf("请只连接一台已授权的 USB 手机")
	}
	file := configFile()
	if file == "" {
		return fmt.Errorf("无法定位配置目录")
	}
	if err := os.MkdirAll(filepath.Dir(file), 0700); err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(file), "bind-")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, err = f.WriteString(id + "\n")
	closeErr := f.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	return os.Rename(f.Name(), file)
}
func readBinding() string {
	raw, e := os.ReadFile(configFile())
	id := strings.TrimSpace(string(raw))
	if e != nil || !validID.MatchString(id) {
		return ""
	}
	return id
}
func present(list, id string) (bool, bool) {
	if !strings.Contains(list, "List of devices attached") {
		return false, false
	}
	for _, line := range strings.Split(list, "\n") {
		f := strings.Fields(line)
		if len(f) >= 2 && f[0] == id {
			return f[1] == "device", false
		}
	}
	return false, true
}
func desktopReady(ctx context.Context) bool {
	if runtime.GOOS != "linux" {
		return true
	}
	ctx, cancel := context.WithTimeout(ctx, 1300*time.Millisecond)
	defer cancel()
	out, err := exec.CommandContext(ctx, "gdbus", "call", "--session", "--dest", "org.gnome.ScreenSaver", "--object-path", "/org/gnome/ScreenSaver", "--method", "org.gnome.ScreenSaver.GetActive").Output()
	return err == nil && strings.TrimSpace(string(out)) == "(false,)"
}
func unlocked(policy string) bool {
	return strings.Contains(policy, "showing=false") && strings.Contains(policy, "interactiveState=INTERACTIVE_STATE_AWAKE")
}
func matchingIP(phone net.IP, addrs []net.Addr) string {
	if phone.To4() == nil || !phone.IsPrivate() {
		return ""
	}
	found := ""
	for _, addr := range addrs {
		ip, network, e := net.ParseCIDR(addr.String())
		if e != nil || ip.To4() == nil || ip.Equal(phone) || !ip.IsPrivate() || !network.Contains(phone) {
			continue
		}
		if found != "" && found != ip.String() {
			return ""
		}
		found = ip.String()
	}
	return found
}
func standbyAddress(id string) string {
	if auto.usbOnly {
		return ""
	}
	output := adb("-s", id, "shell", "ip", "-4", "-o", "addr", "show", "wlan0")
	fields := strings.Fields(output)
	for i, v := range fields {
		if v == "inet" && i+1 < len(fields) {
			phone, _, err := net.ParseCIDR(fields[i+1])
			if err != nil {
				return ""
			}
			addrs, _ := net.InterfaceAddrs()
			return matchingIP(phone, addrs)
		}
	}
	return ""
}
func automaticDisplay(screens []display) (display, bool) {
	if runtime.GOOS == "linux" {
		return display{Name: "GNOME · 2340 × 1080", W: 2340, H: 1080}, true
	}
	var d display
	count := 0
	for _, x := range screens {
		if !x.Primary {
			count++
			d = x
		}
	}
	return d, count == 1
}
func stopByUser(s *session) {
	mu.Lock()
	defer mu.Unlock()
	if s != active {
		if s != nil {
			s.cancel()
		}
		return
	}
	auto.held.Store(true)
	auto.generation.Add(1)
	message = "已停止共享"
	if s != nil {
		s.cancel()
	}
}
func idleStatus(t string) {
	mu.Lock()
	defer mu.Unlock()
	if active == nil {
		message = t
	}
}

type monitorState struct {
	absent int
	retry  int
	next   time.Time
}

func (m *monitorState) plug(gone bool) bool {
	if !gone {
		m.absent = 0
		return false
	}
	m.absent++
	if m.absent == 2 {
		m.retry = 0
		m.next = time.Time{}
		return true
	}
	return false
}
func (m *monitorState) fail(now time.Time) {
	m.retry++
	m.next = now.Add(time.Second * time.Duration(1<<min(m.retry, 5)))
}
func monitor(ctx context.Context) {
	m := monitorState{}
	var last *session
	var start time.Time
	var seen uint64
	for ctx.Err() == nil {
		if !start.IsZero() {
			select {
			case <-ctx.Done():
				return
			case <-time.After(1200 * time.Millisecond):
			}
		}
		if start.IsZero() {
			start = time.Now()
		}
		generation := auto.generation.Load()
		if seen != generation {
			seen = generation
			m = monitorState{}
			last = nil
		}
		mu.Lock()
		s := active
		mu.Unlock()
		if s != nil && s.bound == "" {
			continue
		}
		if auto.paused.Load() {
			continue
		}
		ok, gone := present(adb("devices"), auto.serial)
		if m.plug(gone) && generation == auto.generation.Load() {
			auto.held.Store(false)
			last = nil
		}
		now := time.Now()
		if s != nil {
			if s != last {
				start = now
				last = s
			}
			if s.ctx.Err() != nil {
				continue
			}
			if !desktopReady(ctx) {
				s.allowed.Store(false)
				s.cancel()
				last = nil
				continue
			}
			lastBeat := s.last.Load()
			if lastBeat != 0 {
				if now.Sub(start) > 30*time.Second {
					m.retry = 0
				}
				if ok && now.Unix()-lastBeat > 10 {
					// Avoid taking focus from a deliberately backgrounded app.
					// An actual process crash gets a bounded restart.
					if adb("-s", auto.serial, "shell", "pidof", "dev.fannis.mi9screen") == "" {
						s.Lock()
						native := strings.HasPrefix(s.decoder, "Android")
						s.Unlock()
						if native && s.ctx.Err() == nil {
							s.cancel()
							continue
						}
					}
				}
				if m.absent >= 3 && now.Unix()-lastBeat >= 5 {
					s.cancel()
					last = nil
				}
			} else if m.absent >= 2 || now.Sub(start) > 22*time.Second {
				s.cancel()
			}
			continue
		}
		if auto.held.Load() {
			idleStatus("已暂停 · 重新插线或点「立即连接」")
			continue
		}
		if !ok {
			if gone {
				idleStatus("等待已绑定的小米 9 插线")
			} else {
				idleStatus("等待 USB 调试授权")
			}
			continue
		}
		if last != nil {
			if last.last.Load() != 0 && now.Unix()-last.last.Load() >= 55 {
				auto.held.Store(true)
				last = nil
				continue
			}
			m.fail(now)
			last = nil
		}
		if m.retry >= 4 {
			idleStatus("多次连接失败 · 请检查手机和桌面后点「立即连接」")
			continue
		}
		if now.Before(m.next) {
			idleStatus("连接中断，稍后重试")
			continue
		}
		if !desktopReady(ctx) {
			idleStatus("等待 GNOME 桌面解锁")
			continue
		}
		if adb("-d", "get-serialno") != auto.serial {
			idleStatus("仅自动连接一台已绑定的 USB 手机")
			continue
		}
		if !unlocked(adb("-s", auto.serial, "shell", "dumpsys window policy | grep -E 'showing=|interactiveState='")) {
			idleStatus("请唤醒并解锁小米 9")
			continue
		}
		d, valid := automaticDisplay(displays())
		if !valid {
			idleStatus("请手动选择扩展屏，不会自动共享主屏")
			continue
		}
		ip := standbyAddress(auto.serial)
		if ctx.Err() != nil || auto.paused.Load() || auto.held.Load() || auto.generation.Load() != generation {
			continue
		}
		err := launch(ctx, d, "", true, ip, true, false, false, auto.serial, false)
		if err != nil && ip != "" {
			err = launch(ctx, d, "", true, "", true, false, false, auto.serial, false)
		}
		if err != nil {
			m.fail(now)
			idleStatus(err.Error())
		}
	}
}
