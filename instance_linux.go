package main

import (
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"
)

func instance(urlString string) (func(), bool) {
	dir := os.Getenv("XDG_RUNTIME_DIR")
	if dir == "" {
		dir = filepath.Dir(configFile())
	}
	if dir == "" || dir == "." {
		return func() {}, true
	}
	dir = filepath.Join(dir, "mi9screen")
	if os.MkdirAll(dir, 0700) != nil {
		return func() {}, false
	}
	f, err := os.OpenFile(filepath.Join(dir, "instance.lock"), os.O_RDWR|os.O_CREATE, 0600)
	if err != nil {
		return func() {}, false
	}
	name := filepath.Join(dir, "panel")
	if syscall.Flock(int(f.Fd()), syscall.LOCK_NB|syscall.LOCK_EX) != nil {
		f.Close()
		for i := 0; i < 15; i++ {
			b, _ := os.ReadFile(name)
			u, e := url.Parse(string(b))
			if e == nil && u.Scheme == "http" && u.Hostname() == "127.0.0.1" && u.User == nil && strings.HasSuffix(u.Path, "/") {
				if os.Getenv("MI9_NO_BROWSER") == "" {
					openURL(u.String())
				}
				break
			}
			time.Sleep(60 * time.Millisecond)
		}
		return func() {}, false
	}
	if os.WriteFile(name, []byte(urlString), 0600) != nil {
		f.Close()
		return func() {}, false
	}
	return func() { os.Remove(name); f.Close() }, true
}
