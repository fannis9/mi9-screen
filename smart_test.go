package main

import (
	"bufio"
	"bytes"
	"context"
	"fmt"
	"image"
	"image/jpeg"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"time"
)

// Two separate loopback listeners and synthetic content. Android test is opt-in.
func TestChromeFailover(t *testing.T)      { checkSwitch(t, false) }
func TestNoUnverifiedStandby(t *testing.T) { checkSwitch(t, true) }
func checkSwitch(t *testing.T, blocked bool) {
	phone := os.Getenv("MI9_ANDROID_AVC_TEST")
	if phone == "" && os.Getenv("MI9_CHROME_TEST") == "" {
		t.Skip("set MI9_CHROME_TEST=1 to launch headless Chrome")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
	defer cancel()
	s := &session{ctx: ctx, cancel: cancel, d: display{W: 320, H: 180}, path: "/" + key() + "/", changed: make(chan struct{}), moved: make(chan struct{}), mode: make(chan bool, 1)}
	s.once.Do(func() {})
	var buf bytes.Buffer
	jpeg.Encode(&buf, image.NewRGBA(image.Rect(0, 0, 320, 180)), nil)
	native := phone != "" && os.Getenv("MI9_NATIVE_TEST") == "1"
	boost := !blocked && (phone == "" || native)
	s.performance.Store(boost)
	if boost {
		buf.Write(make([]byte, 48000))
	}
	s.send(buf.Bytes())
	var stalled atomic.Bool
	var reports, forbidden atomic.Int32
	if blocked {
		saved := viewer
		defer func() { viewer = saved }()
		viewer = strings.Replace(viewer, "if(transport)live();", `
    const original=request;
    request=async(path,opts,wifi)=>{
      if(wifi&&path==='ping')throw Error('standby offline');
      if(wifi&&path.startsWith('stream'))await fetch('unexpected');
      return original(path,opts,wifi)
    };
    if(transport)live();`, 1)
	}
	usb := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {

		if r.URL.Path == s.path+"unexpected" {
			forbidden.Add(1)
		}
		if stalled.Load() {
			http.Error(w, "offline", 503)
			return
		}
		if r.URL.Path == s.path+"report" {
			reports.Add(1)
		}
		s.ServeHTTP(w, r)
	}))
	s.host = strings.TrimPrefix(usb.URL, "http://")
	wifi := httptest.NewServer(http.HandlerFunc(s.wireless))
	s.backup = newStandby(strings.TrimPrefix(wifi.URL, "http://"))
	defer func() {
		cancel()
		usb.CloseClientConnections()
		wifi.CloseClientConnections()
		usb.Close()
		wifi.Close()
	}()
	expected := "JPEG"
	if phone != "" {
		data, err := os.Open(phone)
		if err != nil {
			t.Fatal(err)
		}
		defer data.Close()
		expected = "WebCodecs H.264"
		if native {
			expected = "Android MediaCodec H.264"
		}
		s.disable = make(chan struct{})
		s.video.Store(true)
		s.prefer = true
		s.d = display{W: 1560, H: 720}
		var units [][]byte
		sc := bufio.NewScanner(data)
		sc.Split(splitAU)
		sc.Buffer(make([]byte, 512*1024), 8000000)
		for sc.Scan() {
			units = append(units, bytes.Clone(sc.Bytes()))
		}
		if len(units) < 20 || !keyFrame(units[0]) {
			t.Fatal("need synthetic Annex B fixture")
		}
		serial := device()
		if serial == "" {
			t.Fatal("connect one test phone")
		}
		route := func(addr string) string {
			target := "tcp:" + strings.Split(addr, ":")[1]
			p := strings.Split(addr, ":")[1]
			adb("-s", serial, "reverse", "--no-rebind", target, target)
			if !strings.Contains(adb("-s", serial, "reverse", "--list"), target+" "+target) {
				t.Fatal("ADB reverse")
			}
			t.Cleanup(func() { adb("-s", serial, "reverse", "--remove", "tcp:"+p) })
			return "127.0.0.1:" + p
		}
		s.host = route(s.host)
		s.backup = newStandby(route(s.backup.address))
		go func() {
			for i := 0; ctx.Err() == nil; i++ {
				s.pushVideo(units[i%len(units)], "VA-API test")
				time.Sleep(time.Second / 60)
			}
		}()
		if native {
			adb("-s", serial, "shell", "am", "start", "-n", "dev.fannis.mi9screen/.Connect", "--es", "session", "http://"+s.host+s.path)
		} else {
			t.Log(strings.ReplaceAll(adb("-s", serial, "shell", "am", "start", "-a", "android.intent.action.VIEW", "-d", fmt.Sprint("http://", s.host, s.path), "com.android.chrome"), s.path, "[test]"))
		}
	} else {
		cmd := exec.CommandContext(ctx, "google-chrome", "--headless", "--no-first-run", "--disable-background-networking", "--disable-background-timer-throttling", "--user-data-dir="+t.TempDir(), usb.URL+s.path)
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		defer func() { cmd.Process.Signal(syscall.SIGTERM); cmd.Wait(); time.Sleep(350 * time.Millisecond) }()
	}
	await := func(link string) {
		deadline := time.Now().Add(7 * time.Second)
		for {
			s.Lock()
			a, b, c := s.link, s.backupAt, s.decoder
			s.Unlock()
			if a == link && (blocked || b > 0) && c == expected {
				t.Log(link, expected, "decoded")
				return
			}
			if time.Now().After(deadline) {
				t.Fatalf("want %s, got %s backup=%d codec=%s", link, a, b, c)
			}
			time.Sleep(100 * time.Millisecond)
		}
	}
	await("USB")
	if boost {
		for i := 0; i < 50; i++ {
			if !native {
				s.send(buf.Bytes())
			}
			time.Sleep(100 * time.Millisecond)
			s.Lock()
			sample := s.stats
			ok := s.stats.Split > 0 && s.stats.FPS > 0 && s.stats.WiFi > 0 && s.stats.Repairs == 0
			s.Unlock()
			if ok {
				t.Log("dual", sample)
				break
			}
			if i == 49 {
				t.Fatalf("dual stream failed: %+v", sample)
			}
		}
	}
	stalled.Store(true)
	usb.CloseClientConnections()
	if blocked {
		time.Sleep(2200 * time.Millisecond)
		if forbidden.Load() != 0 {
			t.Fatal("switched to a failed backup")
		}
		s.Lock()
		s.link = ""
		s.Unlock()
		t.Log("offline standby attempts:", forbidden.Load(), "initial reports", reports.Load())
	} else {
		await("Wi-Fi")
	}
	stalled.Store(false)
	await("USB")
}
