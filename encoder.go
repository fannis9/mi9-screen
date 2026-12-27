package main

import (
	"bufio"
	"context"
	"fmt"
	"os"
	"os/exec"
	"time"
)

// Split the Annex B stream on access unit delimiters inserted by FFmpeg.
func splitAU(data []byte, eof bool) (int, []byte, error) {
	seen := false
	for i := 2; i+1 < len(data); i++ {
		if data[i] == 1 && data[i-1] == 0 && data[i-2] == 0 && data[i+1]&31 == 9 {
			if seen {
				n := i - 2
				if n > 0 && data[n-1] == 0 {
					n--
				}
				return n, data[:n], nil
			}
			seen = true
		}
	}
	if eof && len(data) > 0 {
		return len(data), data, nil
	}
	return 0, nil, nil
}

// Windows uses an optional portable FFmpeg executable. Only hardware encoders
// are selected. An unavailable device or slow startup leaves JPEG available.
func ffmpegVideo(ctx context.Context, s *session, w, h int) chan []byte {
	path := local("ffmpeg.exe")
	if _, err := os.Stat(path); err != nil {
		path, _ = exec.LookPath("ffmpeg.exe")
	}
	if path == "" || w%2 != 0 || h%2 != 0 {
		s.downgrade()
		return nil
	}
	frames := make(chan []byte, 1)
	go func() {
		defer s.downgrade()
		for _, enc := range []string{"h264_nvenc", "h264_qsv", "h264_amf"} {
			if !s.video.Load() || ctx.Err() != nil {
				return
			}
			child, kill := context.WithCancel(ctx)
			args := []string{"-hide_banner", "-loglevel", "error", "-nostdin", "-f", "rawvideo", "-pix_fmt", "bgra", "-video_size", fmt.Sprintf("%dx%d", w, h), "-framerate", "30", "-i", "pipe:0", "-an", "-vf", "format=nv12", "-c:v", enc, "-b:v", "9M", "-g", "15", "-bf", "0"}
			switch enc {
			case "h264_nvenc":
				args = append(args, "-preset", "p2", "-tune", "ull", "-zerolatency", "1")
			case "h264_qsv":
				args = append(args, "-async_depth", "1")
			case "h264_amf":
				args = append(args, "-usage", "ultralowlatency")
			}
			args = append(args, "-bsf:v", "h264_metadata=aud=insert", "-flush_packets", "1", "-f", "h264", "pipe:1")
			cmd := exec.CommandContext(child, path, args...)
			input, err := cmd.StdinPipe()
			if err != nil {
				kill()
				return
			}
			out, err := cmd.StdoutPipe()
			if err != nil {
				kill()
				return
			}
			if cmd.Start() != nil {
				kill()
				continue
			}
			go func() {
				defer input.Close()
				for {
					select {
					case <-child.Done():
						return
					case <-s.disable:
						kill()
						return
					case f := <-frames:
						if _, e := input.Write(f); e != nil {
							return
						}
					}
				}
			}()
			timer := time.AfterFunc(1400*time.Millisecond, kill)
			sc := bufio.NewScanner(out)
			sc.Buffer(make([]byte, 256*1024), 8*1024*1024)
			sc.Split(splitAU)
			started := false
			for sc.Scan() {
				if !started && !keyFrame(sc.Bytes()) {
					continue
				}
				started = true
				timer.Reset(2400 * time.Millisecond)
				s.pushVideo(append([]byte(nil), sc.Bytes()...), enc)
			}
			timer.Stop()
			kill()
			cmd.Wait()
			if started {
				return
			}
		}
	}()
	return frames
}
