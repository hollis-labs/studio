package stage

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/jpeg"
	"image/png"
	"io"
	"math"
	"os"
	"os/exec"
	"strconv"
	"sync"
	"sync/atomic"
	"time"
)

// fps is the recording's frame rate.
const fps = 30

// ticks is how many output frames at fps cover the time from 0 up to (not including) t: frame k
// is shown at k/fps, so the frames before t are those with k/fps < t, ceil(t*fps) of them.
func ticks(t time.Duration) int {
	if t <= 0 {
		return 0
	}
	n := t.Nanoseconds() * fps
	return int((n + int64(time.Second) - 1) / int64(time.Second))
}

// pacer turns frames that come at irregular times (a screencast sends one when the page
// changes, none while it is still) into a constant frame rate: each output frame k (time k/fps)
// is the newest frame that came at or before k/fps. A frame is written once it is known how long
// it lasts, that is when the next one comes (or at the end), as many times as there are output
// frames until then. Frames that come between two output frames are dropped, as a camera would.
type pacer struct {
	w       io.Writer
	written int // output frames written so far
	pending []byte
	at      time.Duration // when the pending frame came
}

// push takes a frame that came at t (from the recording's start; never earlier than the frame
// before it).
func (p *pacer) push(frame []byte, t time.Duration) error {
	if p.pending != nil {
		if t < p.at {
			t = p.at
		}
		if err := p.fill(ticks(t)); err != nil {
			return err
		}
	}
	p.pending, p.at = frame, t
	return nil
}

// fill writes the pending frame until there are upTo output frames.
func (p *pacer) fill(upTo int) error {
	for ; p.written < upTo; p.written++ {
		if _, err := p.w.Write(p.pending); err != nil {
			return err
		}
	}
	return nil
}

// finish writes the last frame up to end (at least once), and returns the output's length.
func (p *pacer) finish(end time.Duration) (time.Duration, error) {
	if p.pending == nil {
		return 0, errNoFrames
	}
	if end < p.at {
		end = p.at
	}
	if err := p.fill(max(ticks(end), p.written+1)); err != nil {
		return 0, err
	}
	return time.Duration(p.written) * time.Second / fps, nil
}

var errNoFrames = errors.New("the browser sent no frames")

// frameClock places screencast frames on the recording's clock. Chrome stamps each frame with
// when it was drawn (metadata.timestamp, seconds); the first frame's stamp is pinned to when it
// arrived, and later frames keep their spacing from it, so the arrival jitter of the WebSocket
// does not move them. A frame with no stamp is placed when it arrived.
type frameClock struct {
	start   time.Time // the recording's zero: the first frame's arrival
	first   float64   // the first frame's stamp
	started bool
	last    time.Duration
}

func (c *frameClock) place(stamp float64, arrived time.Time) time.Duration {
	if !c.started {
		c.start, c.first, c.started = arrived, stamp, true
		return 0
	}
	var t time.Duration
	if stamp > 0 && c.first > 0 {
		t = time.Duration((stamp - c.first) * float64(time.Second))
		// A stamp far from the arrival (a clock jump) is not trusted.
		if d := arrived.Sub(c.start) - t; d > 2*time.Second || d < -2*time.Second {
			t = arrived.Sub(c.start)
		}
	} else {
		t = arrived.Sub(c.start)
	}
	if t < c.last {
		t = c.last
	}
	c.last = t
	return t
}

// frame is one screencast frame, decoded, at its place on the recording's clock.
type frame struct {
	jpeg []byte
	t    time.Duration
}

// recorder takes the screencast frames, paces them into ffmpeg (JPEG over a pipe, H.264 out),
// and keeps the poster frame.
type recorder struct {
	clock  frameClock
	clockM sync.Mutex
	first  chan struct{} // closed when the first frame came
	gotOne atomic.Bool

	frames chan frame
	sendMu sync.Mutex    // guards sending on frames against closing it
	shut   bool          // frames is closed
	done   chan struct{} // the writer has finished
	werr   error

	enc    *proc
	stdin  io.WriteCloser
	encLog *tail
	pace   *pacer

	// The poster: the first frame at or after posterAfter (set once the first visible step has
	// played) that is not a blank page; else the last frame.
	posterAfter atomic.Int64 // ns; -1 until set
	poster      []byte
	last        []byte
	dropped     atomic.Int64
}

// encoderArgs are ffmpeg's arguments: JPEG frames on stdin at a constant fps, H.264 out in
// yuv420p at the viewport's size (even), with the index at the front so it plays as it loads.
func encoderArgs(width, height int, out string) []string {
	return []string{
		"-hide_banner", "-loglevel", "error", "-nostdin",
		"-f", "image2pipe", "-framerate", strconv.Itoa(fps), "-c:v", "mjpeg", "-i", "pipe:0",
		"-vf", fmt.Sprintf("scale=%d:%d:flags=bicubic:out_range=tv,format=yuv420p", width&^1, height&^1),
		"-c:v", "libx264", "-preset", "veryfast", "-crf", "23", "-pix_fmt", "yuv420p", "-r", strconv.Itoa(fps),
		"-movflags", "+faststart", "-y", out,
	}
}

// newRecorder starts ffmpeg writing out.
func newRecorder(ffmpeg string, width, height int, out string) (*recorder, error) {
	cmd := exec.Command(ffmpeg, encoderArgs(width, height, out)...) //nolint:gosec // the owner's ffmpeg_path setting
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	r := &recorder{first: make(chan struct{}), frames: make(chan frame, 1024), done: make(chan struct{}), encLog: newTail(4000)}
	cmd.Stdout, cmd.Stderr = r.encLog, r.encLog
	enc, err := startProc("ffmpeg", cmd)
	if err != nil {
		return nil, fmt.Errorf("start ffmpeg (%s): %w", ffmpeg, err)
	}
	r.enc, r.stdin = enc, stdin
	r.pace = &pacer{w: stdin}
	r.posterAfter.Store(-1)
	go r.write()
	return r, nil
}

// screencastFrame is Page.screencastFrame's params.
type screencastFrame struct {
	Data      string `json:"data"`
	SessionID int    `json:"sessionId"`
	Metadata  struct {
		Timestamp float64 `json:"timestamp"`
	} `json:"metadata"`
}

// onFrame takes one Page.screencastFrame event (on the CDP reading goroutine): it acks it at
// once, so Chrome sends the next, and queues it for the writer.
func (r *recorder) onFrame(c *cdp, params json.RawMessage) {
	var f screencastFrame
	if json.Unmarshal(params, &f) != nil {
		return
	}
	c.notify(context.Background(), "Page.screencastFrameAck", map[string]any{"sessionId": f.SessionID})
	data, err := base64.StdEncoding.DecodeString(f.Data)
	if err != nil || len(data) == 0 {
		return
	}
	r.clockM.Lock()
	t := r.clock.place(f.Metadata.Timestamp, time.Now())
	r.clockM.Unlock()
	r.sendMu.Lock()
	defer r.sendMu.Unlock()
	if r.shut {
		return
	}
	select {
	case r.frames <- frame{jpeg: data, t: t}:
		if r.gotOne.CompareAndSwap(false, true) {
			close(r.first)
		}
	default:
		r.dropped.Add(1) // the encoder is far behind; the pacer holds the previous frame instead
	}
}

// closeFrames stops taking frames; the writer ends once it has written what it has.
func (r *recorder) closeFrames() {
	r.sendMu.Lock()
	defer r.sendMu.Unlock()
	if !r.shut {
		r.shut = true
		close(r.frames)
	}
}

// since is the time on the recording's clock now (0 before the first frame).
func (r *recorder) since() time.Duration {
	r.clockM.Lock()
	defer r.clockM.Unlock()
	if !r.clock.started {
		return 0
	}
	return time.Since(r.clock.start)
}

// markPoster asks for the poster from frames at or after t.
func (r *recorder) markPoster(t time.Duration) {
	r.posterAfter.CompareAndSwap(-1, int64(t))
}

func (r *recorder) write() {
	defer close(r.done)
	for f := range r.frames {
		if r.werr == nil {
			r.werr = r.pace.push(f.jpeg, f.t)
		}
		r.last = f.jpeg
		if r.poster == nil {
			if after := r.posterAfter.Load(); after >= 0 && int64(f.t) >= after && meaningful(f.jpeg) {
				r.poster = f.jpeg
			}
		}
	}
}

// finish ends the recording at end (on its clock): the last frame is held until then, ffmpeg
// closes the file. It returns the video's length.
func (r *recorder) finish(end time.Duration, timeout time.Duration) (time.Duration, error) {
	r.closeFrames()
	<-r.done
	length, err := time.Duration(0), r.werr
	if err == nil {
		length, err = r.pace.finish(end)
	}
	_ = r.stdin.Close()
	select {
	case <-r.enc.done:
	case <-time.After(timeout):
		r.enc.stop(2 * time.Second)
		return length, errors.New("ffmpeg did not finish the video in time")
	}
	if r.enc.err != nil {
		msg := r.encLog.String()
		if msg == "" {
			msg = r.enc.err.Error()
		}
		return length, fmt.Errorf("ffmpeg: %s", clip(msg, 600))
	}
	if err != nil {
		return length, err
	}
	return length, nil
}

// stop ends ffmpeg at once (the run could not record at all).
func (r *recorder) stop() {
	r.closeFrames()
	<-r.done
	_ = r.stdin.Close()
	r.enc.stop(2 * time.Second)
}

// writePoster writes the poster frame (or the last frame) as a PNG.
func (r *recorder) writePoster(path string) error {
	src := r.poster
	if src == nil {
		src = r.last
	}
	if src == nil {
		return errNoFrames
	}
	img, err := jpeg.Decode(bytes.NewReader(src))
	if err != nil {
		return err
	}
	f, err := os.Create(path) //nolint:gosec // inside the run's own directory
	if err != nil {
		return err
	}
	if err := png.Encode(f, img); err != nil {
		_ = f.Close()
		return err
	}
	return f.Close()
}

// meaningful reports whether a frame shows something: its brightness varies (a blank page or a
// loading screen is one flat colour).
func meaningful(b []byte) bool {
	img, err := jpeg.Decode(bytes.NewReader(b))
	if err != nil {
		return false
	}
	return lumaSpread(img) >= 12
}

// lumaSpread is the standard deviation of brightness over a grid of samples (0 to 255).
func lumaSpread(img image.Image) float64 {
	bb := img.Bounds()
	if bb.Dx() == 0 || bb.Dy() == 0 {
		return 0
	}
	var sum, sq float64
	n := 0
	for y := bb.Min.Y; y < bb.Max.Y; y += max(1, bb.Dy()/48) {
		for x := bb.Min.X; x < bb.Max.X; x += max(1, bb.Dx()/48) {
			r, g, b, _ := img.At(x, y).RGBA()
			l := (0.299*float64(r) + 0.587*float64(g) + 0.114*float64(b)) / 257
			sum += l
			sq += l * l
			n++
		}
	}
	mean := sum / float64(n)
	return math.Sqrt(max(0, sq/float64(n)-mean*mean))
}
