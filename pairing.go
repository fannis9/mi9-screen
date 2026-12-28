package main

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"crypto/tls"
	"crypto/x509"
	"encoding/base32"
	"encoding/json"
	"fmt"
	"math/big"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"time"
)

// Pin the desktop public key before sending either the one-time code or the
// saved token. A new certificate covers the selected interface each session.
type apkPair struct {
	devices   map[string]string
	guest     bool
	cert      tls.Certificate
	pin, code string
	expires   time.Time
	attempts  int
	tokenFile string
}

func wirelessFile(name string) string {
	if configFile() == "" {
		return ""
	}
	return filepath.Join(filepath.Dir(configFile()), name)
}
func privateWrite(path string, data []byte) error {
	f, err := os.CreateTemp(filepath.Dir(path), "wifi-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, err = f.Write(data)
	closeErr := f.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	return os.Rename(f.Name(), path)
}
func newAPKPair(ip, dir string) (*apkPair, error) {
	if dir == "" || net.ParseIP(ip) == nil {
		return nil, fmt.Errorf("无法初始化无线配对")
	}
	if err := os.MkdirAll(dir, 0700); err != nil {
		return nil, err
	}
	file := filepath.Join(dir, "wifi-key")
	raw, err := os.ReadFile(file)
	if os.IsNotExist(err) {
		k, e := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
		if e != nil {
			return nil, e
		}
		raw, err = x509.MarshalECPrivateKey(k)
		if err == nil {
			err = privateWrite(file, raw)
		}
	}
	if err != nil {
		return nil, err
	}
	k, err := x509.ParseECPrivateKey(raw)
	if err != nil {
		return nil, err
	}
	now := time.Now()
	serial, err := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 128))
	if err != nil {
		return nil, err
	}
	tmpl := &x509.Certificate{SerialNumber: serial, NotBefore: now.Add(-24 * time.Hour), NotAfter: now.Add(365 * 24 * time.Hour), IPAddresses: []net.IP{net.ParseIP(ip)}, KeyUsage: x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &k.PublicKey, k)
	if err != nil {
		return nil, err
	}
	pub, err := x509.MarshalPKIXPublicKey(&k.PublicKey)
	if err != nil {
		return nil, err
	}
	digest := sha256.Sum256(pub)
	var secret [5]byte
	rand.Read(secret[:])
	return &apkPair{cert: tls.Certificate{Certificate: [][]byte{der}, PrivateKey: k}, pin: base32.StdEncoding.EncodeToString(digest[:10]), code: base32.StdEncoding.EncodeToString(secret[:]), expires: now.Add(2 * time.Minute), tokenFile: filepath.Join(dir, "wifi-phone")}, nil
}
func (s *session) invitation() string {
	if p := s.apk; p != nil {
		ip, _, _ := net.SplitHostPort(s.host)
		return "mi9screen:1:" + ip + ":" + p.pin + p.code
	}
	return "http://" + s.host + "/pair/" + s.ticket
}
func (s *session) pairAPK(w http.ResponseWriter, r *http.Request) {
	if r.Method != "POST" || r.Header.Get("X-Mi9") != "native" {
		http.NotFound(w, r)
		return
	}
	var q struct {
		Code, Token string
		Remember    bool
	}
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 512)).Decode(&q) != nil {
		http.Error(w, "invalid", 400)
		return
	}
	s.Lock()
	defer s.Unlock()
	p := s.apk
	if q.Token != "" {
		saved, err := os.ReadFile(p.tokenFile)
		if p.guest || err != nil || len(saved) != 40 || subtle.ConstantTimeCompare(saved, []byte(q.Token)) != 1 {
			http.Error(w, "forgotten", 403)
			return
		}
	} else {
		if s.paired || time.Now().After(p.expires) || p.attempts >= 8 {
			http.Error(w, "expired", 410)
			return
		}
		p.attempts++
		if subtle.ConstantTimeCompare([]byte(q.Code), []byte(p.code)) != 1 {
			http.Error(w, "invalid", 403)
			return
		}
	}
	token := ""
	if q.Remember && q.Token == "" {
		token = key()
		if err := privateWrite(p.tokenFile, []byte(token)); err != nil {
			http.Error(w, "storage", 500)
			return
		}
	} else if q.Token == "" {
		// Earlier remembered phones cannot join this guest's session.
		p.guest = true
	}
	s.paired = true
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]string{"path": s.path, "token": token})
}
