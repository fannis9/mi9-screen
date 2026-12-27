package main

import (
	"context"
	"encoding/binary"
	"fmt"
	"io"
	"os"
	"os/exec"
)

func displays() []display {
	return []display{{Name: "GNOME · 新建扩展屏 1560 × 720", W: 1560, H: 720}}
}
func openURL(url string) { exec.Command("xdg-open", url).Run() }
func source(ctx context.Context, s *session) error {
	cmd := exec.Command("/usr/bin/python3", "-B", local("bridge.py"))
	if s.allowed.Load() {
		cmd.Args = append(cmd.Args, "--touch")
	}
	if s.video.Load() {
		cmd.Args = append(cmd.Args, "--hw")
	}
	if s.d.W == 2340 {
		cmd.Args = append(cmd.Args, "--native")
	}
	cmd.Stderr = os.Stderr
	in, err := cmd.StdinPipe()
	if err != nil {
		return err
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	if err = cmd.Start(); err != nil {
		return err
	}
	defer cmd.Wait()
	defer in.Close()
	defer out.Close()
	go s.dispatch(ctx, func(e gesture) error {
		_, err := fmt.Fprintf(in, "%s %d %d %d\n", e.Op, e.X, e.Y, e.N)
		return err
	})
	go func() {
		fallback := s.disable
		for {
			select {
			case <-ctx.Done():
				in.Close()
				return
			case <-fallback:
				fallback = nil
				in.Write([]byte("jpeg\n"))
			case <-s.refresh:
				in.Write([]byte("refresh\n"))
			case sharp := <-s.mode:
				if sharp {
					in.Write([]byte("1\n"))
				} else {
					in.Write([]byte("0\n"))
				}
			}
		}
	}()
	for {
		var h [3]int32
		if err := binary.Read(out, binary.LittleEndian, &h); err != nil {
			return fmt.Errorf("GNOME 采集已结束，请检查 Wayland 和 PipeWire")
		}
		if h[2] < 0 || h[2] > 8000000 {
			return fmt.Errorf("无效画面")
		}
		if h[2] == 0 {
			s.move(int(h[0]), int(h[1]))
			continue
		}
		buf := make([]byte, h[2])
		if _, err := io.ReadFull(out, buf); err != nil {
			return err
		}
		if h[0] == -3 {
			s.pushVideo(buf, "VA-API H.264")
		} else {
			s.send(buf)
		}
	}
}
