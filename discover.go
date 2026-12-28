package main

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	_ "embed"
	"encoding/base32"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"mi9screen/internal/dnsmessage"
	"net"
	"net/http"
	"os/exec"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"time"
)

//go:embed discover.py
var browseScript string

const service = "_mi9screen._tcp.local."

var deviceTag = regexp.MustCompile("^MI9-([A-Z2-7]{10})$")

// Ask only for the app's advertised service. Accept the responding address,
// never a host supplied by the browser or an unrelated DNS address record.
func phones(ctx context.Context, ip string) map[string]string {
	found := make(map[string]string)
	interfaces, _ := net.Interfaces()
	var selected *net.Interface
	var subnet *net.IPNet
	for i := range interfaces {
		addresses, _ := interfaces[i].Addrs()
		for _, a := range addresses {
			if v, ok := a.(*net.IPNet); ok && v.IP.String() == ip {
				selected = &interfaces[i]
				subnet = v
			}
		}
	}
	if selected == nil {
		return found
	}
	if runtime.GOOS == "linux" {
		limit, cancel := context.WithTimeout(ctx, 3*time.Second)
		defer cancel()
		out, _ := exec.CommandContext(limit, "/usr/bin/python3", "-I", "-c", browseScript, strconv.Itoa(selected.Index)).Output()
		for _, line := range strings.Split(string(out), "\n") {
			fields := strings.Fields(line)
			if len(fields) != 3 || !deviceTag.MatchString(fields[0]) {
				continue
			}
			a := net.ParseIP(fields[1])
			port, e := strconv.Atoi(fields[2])
			if e == nil && port >= 1024 && port <= 65535 && a.IsPrivate() && subnet.Contains(a) && a.String() != ip {
				found[fields[0]] = net.JoinHostPort(a.String(), fields[2])
			}
		}
		if len(found) > 0 {
			return found
		}
	}
	c, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.ParseIP(ip)})
	if err != nil {
		return found
	}
	defer c.Close()
	q := dnsmessage.Message{Questions: []dnsmessage.Question{{Name: dnsmessage.MustNewName(service), Type: dnsmessage.TypePTR, Class: dnsmessage.ClassINET}}}
	data, err := q.Pack()
	if err != nil {
		return found
	}
	dest := &net.UDPAddr{IP: net.IPv4(224, 0, 0, 251), Port: 5353}
	buf := make([]byte, 8192)
	for i := 0; i < 3 && ctx.Err() == nil; i++ {
		c.WriteToUDP(data, dest)
		c.SetReadDeadline(time.Now().Add(650 * time.Millisecond))
		for len(found) < 32 {
			n, addr, e := c.ReadFromUDP(buf)
			if e != nil {
				break
			}
			if addr.Port != 5353 || !subnet.Contains(addr.IP) || !addr.IP.IsPrivate() || addr.IP.String() == ip {
				continue
			}
			var m dnsmessage.Message
			if m.Unpack(buf[:n]) != nil || !m.Response {
				continue
			}
			for _, r := range append(m.Answers, m.Additionals...) {
				srv, ok := r.Body.(*dnsmessage.SRVResource)
				name := strings.ToUpper(r.Header.Name.String())
				id := strings.TrimSuffix(name, "."+strings.ToUpper(service))
				if ok && id != name && deviceTag.MatchString(id) && srv.Port >= 1024 && r.Header.TTL > 0 {
					found[id] = net.JoinHostPort(addr.IP.String(), strconv.Itoa(int(srv.Port)))
				}
			}
		}
		if len(found) > 0 {
			break
		}
	}
	return found
}

func invite(ctx context.Context, id, addr, invitation string) error {
	d := net.Dialer{Timeout: 2 * time.Second}
	c, err := d.DialContext(ctx, "tcp4", addr)
	if err != nil {
		return err
	}
	defer c.Close()
	c.SetDeadline(time.Now().Add(4 * time.Second))
	var size uint16
	if binary.Read(c, binary.BigEndian, &size) != nil || size > 512 {
		return fmt.Errorf("无效设备")
	}
	pub := make([]byte, size)
	if _, err = io.ReadFull(c, pub); err != nil {
		return err
	}
	digest := sha256.Sum256(pub)
	if "MI9-"+base32.StdEncoding.EncodeToString(digest[:])[:10] != id {
		return fmt.Errorf("设备编号不符")
	}
	parsed, err := x509.ParsePKIXPublicKey(pub)
	if err != nil {
		return err
	}
	k, ok := parsed.(*rsa.PublicKey)
	if !ok || k.N.BitLen() != 2048 || k.E != 65537 {
		return fmt.Errorf("设备不兼容")
	}
	data, err := rsa.EncryptOAEP(sha256.New(), rand.Reader, k, []byte(invitation), nil)
	if err != nil {
		return err
	}
	_, err = c.Write(data)
	return err
}
func (s *session) discover(w http.ResponseWriter, r *http.Request, send bool) {
	if s == nil || s.apk == nil {
		http.Error(w, "请启动 APK 无线共享", 409)
		return
	}
	s.Lock()
	if s.paired || s.ctx.Err() != nil || time.Now().After(s.apk.expires) {
		s.Unlock()
		http.Error(w, "配对已结束", 409)
		return
	}
	id := r.FormValue("id")
	addr := s.apk.devices[id]
	s.Unlock()
	if send {
		if addr == "" || invite(s.ctx, id, addr, s.invitation()) != nil {
			http.Error(w, "手机未响应，请重新查找", 409)
			return
		}
		w.WriteHeader(204)
		return
	}
	ip, _, _ := net.SplitHostPort(s.host)
	found := phones(s.ctx, ip)
	s.Lock()
	s.apk.devices = found
	s.Unlock()
	ids := []string{}
	for id := range found {
		ids = append(ids, id)
	}
	json.NewEncoder(w).Encode(ids)
}
