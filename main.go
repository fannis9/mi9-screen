package main

import (
	"context"
	"crypto/rand"
	"crypto/tls"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"fmt"
	qr "github.com/skip2/go-qrcode"
	"net"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
)

//go:embed screen.html
var viewer string

//go:embed panel.html
var panel string

func local(name string) string { p, _ := os.Executable(); return filepath.Join(filepath.Dir(p), name) }
func key() string              { var b [20]byte; rand.Read(b[:]); return hex.EncodeToString(b[:]) }

type display struct {
	Name       string
	X, Y, W, H int
	Primary    bool
}
type session struct {
	streamState
	boostState
	apk         *apkPair
	browserOnly bool
	bound       string
	input       chan gesture
	allowed     atomic.Bool
	sync.Mutex
	d                          display
	cancel                     context.CancelFunc
	ctx                        context.Context
	mode                       chan bool
	frame                      []byte
	seq, x, y, moves           int
	changed, moved             chan struct{}
	last                       atomic.Int64
	once                       sync.Once
	lan                        bool
	host, path, ticket, secret string
	paired                     bool
}

func (s *session) send(f []byte) {
	s.Lock()
	defer s.Unlock()
	s.group = nil
	s.codec = "JPEG"
	s.frame = f
	s.seq++
	close(s.changed)
	s.changed = make(chan struct{})
}
func (s *session) move(x, y int) {
	s.Lock()
	defer s.Unlock()
	if x != s.x || y != s.y {
		s.moves++
		s.x = x
		s.y = y
		close(s.moved)
		s.moved = make(chan struct{})
	}
}
func (s *session) start() {
	s.once.Do(func() {
		s.last.Store(time.Now().Unix())
		go func() {
			if err := source(s.ctx, s); err != nil && s.ctx.Err() == nil {
				status(err.Error())
				s.cancel()
			}
		}()
		go func() {
			t := time.NewTicker(time.Second)
			defer t.Stop()
			for {
				select {
				case <-s.ctx.Done():
					return
				case <-t.C:
					if time.Now().Unix()-s.last.Load() > 60 {
						status("手机连接超时，已关闭共享")
						s.cancel()
						return
					}
				}
			}
		}()
	})
}
func headers(w http.ResponseWriter) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("X-Frame-Options", "DENY")
	w.Header().Set("X-Content-Type-Options", "nosniff")
}
func (s *session) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	headers(w)
	s.Lock()
	host := s.host
	s.Unlock()
	if s.apk != nil {
		if r.TLS == nil || r.Host != host || s.ctx.Err() != nil {
			http.NotFound(w, r)
			return
		}
		if r.URL.Path == "/join" {
			s.pairAPK(w, r)
			return
		}
		s.Lock()
		paired := s.paired
		s.Unlock()
		if !paired || r.Header.Get("X-Mi9") == "" {
			http.NotFound(w, r)
			return
		}
	}
	if (r.Method != "GET" && !(r.Method == "POST" && r.URL.Path == s.path+"touch")) || r.Host != host || s.ctx.Err() != nil {
		http.NotFound(w, r)
		return
	}
	if s.lan && s.apk == nil {
		if r.URL.Path == "/pair/"+s.ticket {
			s.Lock()
			ok := !s.paired
			s.paired = true
			s.Unlock()
			if !ok {
				http.Error(w, "Pairing link expired", 410)
				return
			}
			http.SetCookie(w, &http.Cookie{Name: "mi9_" + s.ticket[:10], Value: s.secret, Path: s.path, HttpOnly: true, SameSite: http.SameSiteStrictMode})
			// Use a same-site navigation after a QR scanner hands off to the browser.
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			fmt.Fprintf(w, "<meta name=referrer content=no-referrer><script>location.replace('%s')</script><a href='%s'>打开副屏</a>", s.path, s.path)
			return
		}
		c, e := r.Cookie("mi9_" + s.ticket[:10])
		if e != nil || c.Value != s.secret {
			http.NotFound(w, r)
			return
		}
	}
	if !strings.HasPrefix(r.URL.Path, s.path) {
		http.NotFound(w, r)
		return
	}
	path := strings.TrimPrefix(r.URL.Path, s.path)
	switch {
	case path == "android" && (!s.lan || s.apk != nil) && r.Header.Get("X-Mi9") == "native":
		w.Header().Set("Content-Type", "application/json")
		var link json.RawMessage
		if s.backup != nil {
			link = json.RawMessage(s.backup.config)
		}
		json.NewEncoder(w).Encode(map[string]any{"w": s.d.W, "h": s.d.H, "touch": s.allowed.Load(), "hw": s.prefer, "backup": link, "clock": time.Now().UnixMilli()})
	case isAction(path):
		s.action(path, w, r, false)
	case path == "touch":
		s.touch(w, r)
	case path == "":
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		page := strings.NewReplacer("data-width=\"1560\"", fmt.Sprintf("data-width=%q", strconv.Itoa(s.d.W)), "data-height=\"720\"", fmt.Sprintf("data-height=%q", strconv.Itoa(s.d.H))).Replace(viewer)
		if s.allowed.Load() {
			page = strings.Replace(page, `data-touch="off"`, `data-touch="on"`, 1)
		}
		if s.lan {
			page = strings.ReplaceAll(page, "USB ·", "局域网 ·")
		}
		opts := "null"
		if s.backup != nil {
			opts = fmt.Sprintf(`%s,"clock":%d}`, strings.TrimSuffix(s.backup.config, "}"), time.Now().UnixMilli())
		}
		page = strings.Replace(page, "/*TRANSPORT*/null", fmt.Sprintf(`{backup:%s,hw:%t,lan:%t}`, opts, s.prefer, s.lan), 1)
		fmt.Fprint(w, page)
	case path == "stop":
		w.WriteHeader(204)
		stopByUser(s)
	case path == "sharp" || path == "fast":
		select {
		case s.mode <- path == "sharp":
			w.WriteHeader(204)
		default:
			http.Error(w, "busy", 409)
		}
	case path == "pointer":
		w.Header().Set("Content-Type", "text/event-stream")
		fl := w.(http.Flusher)
		for {
			s.Lock()
			x, y, changed := s.x, s.y, s.moved
			s.Unlock()
			http.NewResponseController(w).SetWriteDeadline(time.Now().Add(4 * time.Second))
			if _, err := fmt.Fprintf(w, "retry: 600\ndata: %d %d\n\n", x, y); err != nil {
				return
			}
			fl.Flush()
			select {
			case <-changed:
			case <-time.After(time.Second):
			case <-s.ctx.Done():
				return
			case <-r.Context().Done():
				return
			}
		}
	case strings.HasPrefix(path, "frame/"):
		ack, err := strconv.Atoi(path[6:])
		if err != nil {
			http.NotFound(w, r)
			return
		}
		s.start()
		s.last.Store(time.Now().Unix())
		s.Lock()
		changed, seq := s.changed, s.seq
		s.Unlock()
		if seq == ack || seq == 0 {
			select {
			case <-changed:
			case <-s.ctx.Done():
				w.WriteHeader(410)
				return
			case <-r.Context().Done():
				return
			case <-time.After(time.Second):
				w.WriteHeader(204)
				return
			}
		}
		s.Lock()
		frame, num := s.frame, s.seq
		s.Unlock()
		w.Header().Set("Content-Type", "image/jpeg")
		w.Header().Set("X-Frame", strconv.Itoa(num))
		w.Header().Set("Content-Length", strconv.Itoa(len(frame)))
		w.Write(frame)
	default:
		http.NotFound(w, r)
	}
}
func networks() []string {
	list := []string{}
	ifs, _ := net.Interfaces()
	for _, i := range ifs {
		if i.Flags&net.FlagUp == 0 || i.Flags&net.FlagLoopback != 0 {
			continue
		}
		addrs, _ := i.Addrs()
		for _, a := range addrs {
			ip, _, err := net.ParseCIDR(a.String())
			if err == nil && ip.To4() != nil && ip.IsPrivate() {
				list = append(list, ip.String())
			}
		}
	}
	return list
}

var mu sync.Mutex
var active *session
var message = "选择输出屏幕和连接方式"

func status(text string) { mu.Lock(); message = text; mu.Unlock() }
func launch(parent context.Context, d display, ip string, allow bool, smart string, hw bool, boost, browserOnly bool, bound string, nativeLAN bool) error {
	mu.Lock()
	defer mu.Unlock()
	if parent.Err() != nil || bound != "" && (auto.held.Load() || auto.paused.Load()) {
		return context.Canceled
	}
	if active != nil {
		return fmt.Errorf("请先停止当前共享")
	}
	lan := ip != ""
	if lan {
		ok := false
		for _, addr := range networks() {
			if ip == addr {
				ok = true
			}
		}
		if !ok {
			return fmt.Errorf("请选择本机的局域网 IPv4 地址")
		}
	} else {
		ip = "127.0.0.1"
		if adbPath() == "" {
			return fmt.Errorf("找不到 adb，请把官方 platform-tools 文件夹放在程序旁边")
		}
	}
	port := ":0"
	if lan {
		port = ":47193"
	}
	ln, err := net.Listen("tcp4", ip+port)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithCancel(parent)
	s := &session{ctx: ctx, cancel: cancel, d: d, mode: make(chan bool, 1), changed: make(chan struct{}), moved: make(chan struct{}), x: -1, y: -1, host: ln.Addr().String(), path: "/" + key() + "/", secret: key(), ticket: key(), lan: lan}
	s.browserOnly = browserOnly
	s.bound = bound
	s.refresh = make(chan struct{}, 1)
	s.performance.Store(boost && smart != "")
	s.input = make(chan gesture)
	s.allowed.Store(allow)
	s.disable = make(chan struct{})
	if lan && nativeLAN {
		s.apk, err = newAPKPair(ip, wirelessFile("."))
		if err != nil {
			cancel()
			ln.Close()
			return err
		}
		ln = tls.NewListener(ln, &tls.Config{Certificates: []tls.Certificate{s.apk.cert}, MinVersion: tls.VersionTLS12})
	}
	s.prefer = hw && (!lan || s.apk != nil)
	if smart != "" {
		if lan {
			cancel()
			ln.Close()
			return fmt.Errorf("智能模式需要 USB 启动")
		}
		if err := setupStandby(s, smart); err != nil {
			cancel()
			ln.Close()
			return err
		}
	}
	active = s
	message = "等待 USB 设备授权"
	if lan {
		message = "请用手机扫码，配对码两分钟内有效"
		if s.apk != nil {
			message = "等待手机 · 两分钟内配对，已记住的手机可直接打开 APK"
		}
	}
	srv := &http.Server{Handler: s, ReadHeaderTimeout: 4 * time.Second, IdleTimeout: 8 * time.Second, WriteTimeout: 6 * time.Second, MaxHeaderBytes: 8192}
	go func() {
		if err := srv.Serve(ln); err != http.ErrServerClosed {
			status(err.Error())
			cancel()
		}
	}()
	go func() {
		if lan {
			select {
			case <-ctx.Done():
			case <-time.After(120 * time.Second):
				if s.last.Load() == 0 {
					status("配对超时")
					cancel()
				}
			}
		} else {
			usb(s, ln.Addr().(*net.TCPAddr).Port)
		}
		<-ctx.Done()
		end, done := context.WithTimeout(context.Background(), 500*time.Millisecond)
		if srv.Shutdown(end) != nil {
			srv.Close()
		}
		done()
		mu.Lock()
		active = nil
		mu.Unlock()
	}()
	return nil
}
func adbPath() string {
	name := "adb"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	for _, path := range []string{local("platform-tools/" + name), local(name)} {
		if info, err := os.Stat(path); err == nil && !info.IsDir() {
			return path
		}
	}
	path, _ := exec.LookPath(name)
	return path
}
func adb(args ...string) string {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	output, err := exec.CommandContext(ctx, adbPath(), args...).Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(output))
}
func device() string {
	var ids []string
	for _, line := range strings.Split(adb("devices"), "\n") {
		f := strings.Fields(line)
		if len(f) < 2 || f[1] != "device" || strings.ContainsAny(f[0], ":.") || strings.HasPrefix(f[0], "emulator-") {
			continue
		}
		if want := os.Getenv("MI9_SERIAL"); want != "" && f[0] != want {
			continue
		}
		ids = append(ids, f[0])
	}
	if len(ids) != 1 {
		return ""
	}
	return ids[0]
}
func usb(s *session, port int) {
	target := "tcp:" + strconv.Itoa(port)
	serial, forward := s.bound, ""
	run := func(args ...string) string { return adb(append([]string{"-s", serial}, args...)...) }
	owns := func() bool {
		for _, l := range strings.Split(run("reverse", "--list"), "\n") {
			f := strings.Fields(l)
			if len(f) >= 2 && f[len(f)-2] == forward && f[len(f)-1] == target {
				return true
			}
		}
		return false
	}
	defer func() {
		if forward != "" && owns() {
			run("reverse", "--remove", forward)
		}
	}()
	var opened time.Time
	for s.ctx.Err() == nil {
		if serial == "" {
			serial = device()
			if serial != "" {
				if strings.HasPrefix(adb("-s", serial, "get-devpath"), "local:") {
					serial = ""
				}
			}
		}
		if serial != "" {
			if forward == "" {
				// Explicit phone ports avoid collisions between concurrent tcp:0
				// reverse mappings on older platform-tools.
				forward = target
				s.Lock()
				s.host = "127.0.0.1:" + strconv.Itoa(port)
				s.Unlock()
			}
			owned := owns()
			if !owned {
				if s.bound != "" && adb("-d", "get-serialno") != serial {
					select {
					case <-s.ctx.Done():
						return
					case <-time.After(1500 * time.Millisecond):
						continue
					}
				}
				run("reverse", "--no-rebind", forward, target)
				owned = owns()
				opened = time.Time{}
			}
			if forward != "" && s.last.Load() == 0 && opened.IsZero() && s.ctx.Err() == nil && owned {
				opened = time.Now()
				url := "http://" + s.host + s.path
				if !s.browserOnly && strings.HasPrefix(run("shell", "pm", "path", "dev.fannis.mi9screen"), "package:") && s.ctx.Err() == nil {
					status("请解锁手机，正在启动 Mi9 副屏")
					run("shell", "am", "start", "-n", "dev.fannis.mi9screen/.Connect", "--es", "session", url)
					for i := 0; i < 40 && s.last.Load() == 0; i++ {
						select {
						case <-s.ctx.Done():
							return
						case <-time.After(150 * time.Millisecond):
						}
					}
				}
				if s.ctx.Err() == nil && s.last.Load() == 0 {
					run("shell", "am", "start", "-a", "android.intent.action.VIEW", "-d", "http://"+s.host+s.path, "com.android.chrome")
					status("请解锁手机并在 Chrome 中查看")
				}
			}
		}
		select {
		case <-s.ctx.Done():
			return
		case <-time.After(2 * time.Second):
		}
	}
}

func main() {
	arg := ""
	if len(os.Args) > 1 {
		arg = os.Args[1]
	}
	switch arg {
	case "--pair":
		if e := bindPhone(); e != nil {
			fmt.Fprintln(os.Stderr, e)
			os.Exit(1)
		}
		fmt.Println("已绑定 USB 手机，下一次手动打开程序时自动连接。")
		return
	case "--forget":
		if e := os.Remove(configFile()); e != nil && !os.IsNotExist(e) {
			fmt.Fprintln(os.Stderr, e)
			os.Exit(1)
		}
		return
	case "", "--usb":
		auto.serial = readBinding()
		auto.usbOnly = arg == "--usb"
	case "--manual":
	default:
		fmt.Fprintln(os.Stderr, "Mi9Screen [--pair | --forget | --usb | --manual]")
		return
	}

	ln, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		panic(err)
	}
	root := "/" + key() + "/"
	host := ln.Addr().String()
	url := "http://" + host + root
	release, ok := instance(url)
	if !ok {
		ln.Close()
		return
	}
	defer release()
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)
	defer cancel()
	var lastPanel atomic.Int64
	lastPanel.Store(time.Now().Unix())
	go func() {
		ticker := time.NewTicker(10 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				mu.Lock()
				idle := active == nil
				mu.Unlock()
				if auto.serial == "" && idle && time.Now().Unix()-lastPanel.Load() > 120 {
					cancel()
					return
				}
			}
		}
	}()
	ui := http.NewServeMux()
	ui.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		headers(w)
		if r.Host != host || !strings.HasPrefix(r.URL.Path, root) {
			http.NotFound(w, r)
			return
		}
		path := strings.TrimPrefix(r.URL.Path, root)
		if path != "state" && path != "" && path != "qr" && (r.Method != "POST" || r.Header.Get("Origin") != "http://"+host) {
			http.Error(w, "forbidden", 403)
			return
		}
		switch path {
		case "":
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			fmt.Fprint(w, panel)
		case "state":
			lastPanel.Store(time.Now().Unix())
			mu.Lock()
			s, text := active, message
			mu.Unlock()
			state := map[string]any{"active": s != nil, "text": text, "screens": displays(), "ips": networks(), "adb": adbPath() != "", "os": runtime.GOOS}
			state["auto"] = auto.serial != ""
			_, pairErr := os.Stat(wirelessFile("wifi-phone"))
			state["savedWiFi"] = pairErr == nil
			state["paused"] = auto.paused.Load()
			state["held"] = auto.held.Load()
			if s != nil {
				state["automatic"] = s.bound != ""
				s.Lock()
				state["boost"] = s.performance.Load()
				state["stats"] = s.stats
				state["side"] = s.side != nil
				state["split"] = s.splitCount
				state["repairs"] = s.repairCount
				state["smart"] = s.backup != nil
				state["decoder"] = s.decoder
				state["encoder"] = s.codec
				state["linkMode"] = s.link
				state["backupOK"] = s.backupAt > 0 && time.Now().Unix()-s.backupAt < 6
				state["touch"] = s.allowed.Load()
				state["screen"] = s.d.Name
				state["lan"] = s.lan
				state["apk"] = s.apk != nil
				state["qr"] = s.lan && !s.paired
				state["frames"] = s.seq
				state["moves"] = s.moves
				if s.lan && !s.paired {
					state["link"] = s.invitation()
				}
				s.Unlock()
				if last := s.last.Load(); last > 0 {
					state["text"] = "正在共享"
					if time.Now().Unix()-last > 4 {
						state["text"] = "等待手机重连"
					}
				}
			}
			w.Header().Set("Content-Type", "application/json")
			json.NewEncoder(w).Encode(state)
		case "qr":
			mu.Lock()
			s := active
			mu.Unlock()
			if s == nil || !s.lan {
				http.NotFound(w, r)
				return
			}
			s.Lock()
			defer s.Unlock()
			if s.paired {
				http.NotFound(w, r)
				return
			}
			b, err := qr.Encode(s.invitation(), qr.Medium, 320)
			if err != nil {
				http.Error(w, "QR failed", 500)
				return
			}
			w.Header().Set("Content-Type", "image/png")
			w.Write(b)
		case "resume", "pause":
			if auto.serial == "" {
				http.NotFound(w, r)
				return
			}
			auto.paused.Store(path == "pause")
			auto.held.Store(false)
			auto.generation.Add(1)
			if path == "pause" {
				mu.Lock()
				if active != nil && active.bound != "" {
					active.cancel()
				}
				mu.Unlock()
			}
			w.WriteHeader(204)
		case "start":
			screens := displays()
			idx, e := strconv.Atoi(r.FormValue("idx"))
			if e != nil || idx < 0 || idx >= len(screens) || screens[idx].Name != r.FormValue("name") {
				http.Error(w, "显示器已变更，请刷新", 409)
				return
			}
			if runtime.GOOS == "linux" && r.FormValue("native") == "yes" {
				screens[idx] = display{Name: "GNOME · 2340 × 1080", W: 2340, H: 1080}
			}
			if err := launch(ctx, screens[idx], r.FormValue("ip"), r.FormValue("touch") == "yes", r.FormValue("smart"), r.FormValue("hw") == "yes", r.FormValue("boost") == "yes", r.FormValue("browser") == "yes", "", r.FormValue("apk") == "yes"); err != nil {
				http.Error(w, err.Error(), 409)
				return
			}
			w.WriteHeader(204)
		case "phones", "invite":
			mu.Lock()
			s := active
			mu.Unlock()
			s.discover(w, r, path == "invite")
		case "forgetwifi":
			mu.Lock()
			defer mu.Unlock()
			if active != nil {
				http.Error(w, "请先停止共享", 409)
				return
			}
			if err := os.Remove(wirelessFile("wifi-phone")); err != nil && !os.IsNotExist(err) {
				http.Error(w, "无法撤销配对", 500)
				return
			}
			w.WriteHeader(204)
		case "performance":
			mu.Lock()
			if active != nil && active.backup != nil {
				active.performance.Store(r.FormValue("on") == "1")
			}
			mu.Unlock()
			w.WriteHeader(204)
		case "revoke":
			mu.Lock()
			if active != nil {
				active.allowed.Store(false)
			}
			mu.Unlock()
			w.WriteHeader(204)
		case "allow":
			mu.Lock()
			s := active
			mu.Unlock()
			if s == nil || (!s.lan && s.backup == nil) || runtime.GOOS != "linux" {
				http.NotFound(w, r)
				return
			}
			s.Lock()
			endpoint := s.host
			if s.backup != nil {
				endpoint = s.backup.address
			}
			s.Unlock()
			addr, _, _ := net.SplitHostPort(endpoint)
			cmd := exec.Command("x-terminal-emulator", "-e", local("lan-allow"), addr)
			if term, err := exec.LookPath("ptyxis"); err == nil {
				cmd = exec.Command(term, "--new-window", "--", local("lan-allow"), addr)
			}
			if err := cmd.Start(); err != nil {
				http.Error(w, err.Error(), 500)
				return
			}
			go cmd.Wait()
			w.WriteHeader(204)
		case "stop", "exit":
			mu.Lock()
			auto.held.Store(true)
			auto.generation.Add(1)
			if active != nil {
				active.cancel()
			}
			message = "已关闭共享"
			mu.Unlock()
			w.WriteHeader(204)
			if path == "exit" {
				time.AfterFunc(200*time.Millisecond, cancel)
			}
		default:
			http.NotFound(w, r)
		}
	})
	server := http.Server{Handler: ui, ReadHeaderTimeout: 5 * time.Second}
	go server.Serve(ln)
	if runtime.GOOS != "linux" || os.Getenv("MI9_NO_BROWSER") == "1" {
		fmt.Println("Mi9 Screen · 电脑控制台 / Control panel", url)
	}
	fmt.Println("保持此窗口开启，在控制台选择退出。")
	if auto.serial != "" {
		go monitor(ctx)
	} else if arg == "--usb" {
		ds := displays()
		var extra []display
		for _, screen := range ds {
			if !screen.Primary {
				extra = append(extra, screen)
			}
		}
		if len(extra) == 1 {
			if err := launch(ctx, extra[0], "", true, "", true, false, false, "", false); err != nil {
				status(err.Error())
			}
		}
	}
	if os.Getenv("MI9_NO_BROWSER") == "" {
		go openURL(url)
	}
	<-ctx.Done()
	server.Close()
	for range 65 {
		mu.Lock()
		done := active == nil
		mu.Unlock()
		if done {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
}
