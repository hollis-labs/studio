package stage

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"image"
	"image/color"
	"image/jpeg"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestTicks(t *testing.T) {
	ms := func(n int) time.Duration { return time.Duration(n) * time.Millisecond }
	for _, c := range []struct {
		t    time.Duration
		want int
	}{
		{0, 0}, {-ms(5), 0}, {1, 1}, {ms(33), 1}, {ms(34), 2}, {time.Second / 30, 1}, {time.Second/30 + 1, 2},
		{ms(1000), 30}, {ms(1001), 31}, {ms(50), 2}, {5 * time.Minute, 9000},
	} {
		if got := ticks(c.t); got != c.want {
			t.Errorf("ticks(%s) = %d, want %d", c.t, got, c.want)
		}
	}
}

// countWriter records what the pacer writes: which frame, in order.
type countWriter struct{ seq []string }

func (w *countWriter) Write(b []byte) (int, error) {
	w.seq = append(w.seq, string(b))
	return len(b), nil
}

func runs(seq []string) string {
	var out []string
	for i := 0; i < len(seq); {
		j := i
		for j < len(seq) && seq[j] == seq[i] {
			j++
		}
		out = append(out, seq[i]+"×"+strconv.Itoa(j-i))
		i = j
	}
	return strings.Join(out, " ")
}

// Frames at irregular times become a constant 30 fps: each output frame k shows the newest
// frame that came at or before k/30 s; frames between two output frames are dropped; the last is
// held to the end.
func TestPacerMakesAConstantRate(t *testing.T) {
	ms := func(n int) time.Duration { return time.Duration(n) * time.Millisecond }
	w := &countWriter{}
	p := &pacer{w: w}
	for _, f := range []struct {
		name string
		at   time.Duration
	}{
		{"a", 0},        // output 0 (0 ms)
		{"b", ms(50)},   // shown from output 2 (66.7 ms): a covers 0 and 33.3 ms
		{"c", ms(60)},   // came before output 2 too: replaces b, which is never shown
		{"d", ms(1000)}, // a still second: c held for outputs 2..29, d from 30 (1000 ms)
		{"e", ms(990)},  // out of order (earlier than d): placed at d's time
	} {
		if err := p.push([]byte(f.name), f.at); err != nil {
			t.Fatal(err)
		}
	}
	length, err := p.finish(ms(2000))
	if err != nil {
		t.Fatal(err)
	}
	if got, want := runs(w.seq), "a×2 c×28 e×30"; got != want {
		t.Fatalf("frames %s, want %s", got, want)
	}
	if len(w.seq) != 60 || length != 2*time.Second {
		t.Fatalf("%d frames, %s", len(w.seq), length)
	}
}

func TestPacerEdges(t *testing.T) {
	if _, err := (&pacer{w: &countWriter{}}).finish(time.Second); err != errNoFrames {
		t.Fatalf("no frames: %v", err)
	}
	// One frame, ended at once: written once.
	w := &countWriter{}
	p := &pacer{w: w}
	_ = p.push([]byte("a"), 0)
	if n, _ := p.finish(0); len(w.seq) != 1 || n != time.Second/30 {
		t.Fatalf("%v %s", w.seq, n)
	}
}

func TestFrameClock(t *testing.T) {
	t0 := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	var c frameClock
	if got := c.place(1000.0, t0); got != 0 {
		t.Fatalf("first %s", got)
	}
	// Later frames keep Chrome's spacing, not the arrival jitter.
	if got := c.place(1000.5, t0.Add(530*time.Millisecond)); got != 500*time.Millisecond {
		t.Fatalf("stamped %s", got)
	}
	// A stamp far off the arrival (a clock jump) is not trusted.
	if got := c.place(1100, t0.Add(time.Second)); got != time.Second {
		t.Fatalf("jump %s", got)
	}
	// Never backwards.
	if got := c.place(1000.2, t0.Add(1100*time.Millisecond)); got != time.Second {
		t.Fatalf("backwards %s", got)
	}
	// No stamp: the arrival.
	if got := c.place(0, t0.Add(1500*time.Millisecond)); got != 1500*time.Millisecond {
		t.Fatalf("unstamped %s", got)
	}
}

func testJPEG(t testing.TB, w, h int, shade func(x, y int) uint8) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			v := shade(x, y)
			img.Set(x, y, color.RGBA{v, v, v, 255})
		}
	}
	var b bytes.Buffer
	if err := jpeg.Encode(&b, img, &jpeg.Options{Quality: 80}); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func TestMeaningfulFrames(t *testing.T) {
	flat := testJPEG(t, 64, 40, func(int, int) uint8 { return 20 })
	busy := testJPEG(t, 64, 40, func(x, y int) uint8 { return uint8((x/8 + y/8) % 2 * 200) })
	if meaningful(flat) {
		t.Fatal("a flat frame is not meaningful")
	}
	if !meaningful(busy) {
		t.Fatal("a frame with content is meaningful")
	}
	if meaningful([]byte("not a jpeg")) {
		t.Fatal("not a JPEG")
	}
}

func TestEncoderArgs(t *testing.T) {
	a := strings.Join(encoderArgs(391, 845, "/x/video.mp4"), " ")
	for _, want := range []string{"-f image2pipe -framerate 30 -c:v mjpeg -i pipe:0", "scale=390:844", "format=yuv420p", "-c:v libx264", "-r 30", "-movflags +faststart", "/x/video.mp4"} {
		if !strings.Contains(a, want) {
			t.Errorf("args %q lack %q", a, want)
		}
	}
}

func needTool(t *testing.T, name string) string {
	t.Helper()
	p, err := exec.LookPath(name)
	if err != nil {
		t.Skipf("%s is not installed", name)
	}
	return p
}

// probe reads a video's codec, size, frame rate, pixel format and duration with ffprobe.
type probed struct {
	Codec, PixFmt, Rate string
	Width, Height       int
	Duration            float64
	Frames              int
}

func probe(t *testing.T, path string) probed {
	t.Helper()
	ffprobe := needTool(t, "ffprobe")
	out, err := exec.Command(ffprobe, "-v", "error", "-select_streams", "v:0", "-count_frames", "-show_entries", //nolint:gosec // test
		"stream=codec_name,width,height,r_frame_rate,pix_fmt,nb_read_frames:format=duration", "-of", "json", path).Output()
	if err != nil {
		t.Fatalf("ffprobe: %v", err)
	}
	var r struct {
		Streams []struct {
			CodecName  string `json:"codec_name"`
			Width      int    `json:"width"`
			Height     int    `json:"height"`
			Rate       string `json:"r_frame_rate"`
			PixFmt     string `json:"pix_fmt"`
			ReadFrames string `json:"nb_read_frames"`
		} `json:"streams"`
		Format struct {
			Duration string `json:"duration"`
		} `json:"format"`
	}
	if err := json.Unmarshal(out, &r); err != nil || len(r.Streams) != 1 {
		t.Fatalf("ffprobe output %s: %v", out, err)
	}
	s := r.Streams[0]
	d, _ := strconv.ParseFloat(r.Format.Duration, 64)
	n, _ := strconv.Atoi(s.ReadFrames)
	return probed{Codec: s.CodecName, PixFmt: s.PixFmt, Rate: s.Rate, Width: s.Width, Height: s.Height, Duration: d, Frames: n}
}

// The recorder with a real ffmpeg: frames at irregular times make an H.264 MP4 at 30 fps whose
// length is the recording's, and a poster.
func TestRecorderWithFFmpeg(t *testing.T) {
	ffmpeg := needTool(t, "ffmpeg")
	dir := t.TempDir()
	out := filepath.Join(dir, "video.mp4")
	r, err := newRecorder(ffmpeg, 320, 200, out)
	if err != nil {
		t.Fatal(err)
	}
	flat := testJPEG(t, 320, 200, func(int, int) uint8 { return 10 })
	busy := testJPEG(t, 320, 200, func(x, y int) uint8 { return uint8((x/16 + y/16) % 2 * 220) })
	// Frames as Chrome stamps them (seconds), fed through the CDP event path.
	at := []float64{0, 0.04, 0.3, 0.31, 1.2, 2.0}
	c := &cdp{pending: map[int64]chan cdpReply{}, err: errCDPClosed} // acks go nowhere
	for i, s := range at {
		img := flat
		if i >= 2 {
			img = busy
		}
		params, _ := json.Marshal(map[string]any{"data": base64.StdEncoding.EncodeToString(img), "sessionId": i + 1, "metadata": map[string]any{"timestamp": 5000 + s}})
		r.onFrame(c, params)
		if i == 0 {
			r.markPoster(100 * time.Millisecond)
		}
	}
	<-r.first
	length, err := r.finish(2500*time.Millisecond, 30*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	if length != 2500*time.Millisecond {
		t.Fatalf("length %s", length)
	}
	p := probe(t, out)
	if p.Codec != "h264" || p.PixFmt != "yuv420p" || p.Rate != "30/1" || p.Width != 320 || p.Height != 200 || p.Frames != 75 || p.Duration < 2.45 || p.Duration > 2.55 {
		t.Fatalf("video %+v", p)
	}
	poster := filepath.Join(dir, "poster.png")
	if err := r.writePoster(poster); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(r.poster, busy) {
		t.Fatal("the poster is the first frame with content after the mark")
	}
	if b, _ := os.ReadFile(poster); len(b) < 8 || string(b[1:4]) != "PNG" {
		t.Fatal("poster.png is not a PNG")
	}
	// A frame after the end is not taken.
	r.onFrame(c, []byte(`{"data":"`+base64.StdEncoding.EncodeToString(busy)+`","sessionId":9}`))
}

func TestRecorderReportsAMissingEncoder(t *testing.T) {
	_, err := newRecorder(filepath.Join(t.TempDir(), "no-ffmpeg"), 320, 200, filepath.Join(t.TempDir(), "v.mp4"))
	if err == nil || !strings.Contains(err.Error(), "start ffmpeg") {
		t.Fatalf("err %v", err)
	}
}
