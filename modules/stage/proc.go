package stage

import (
	"bytes"
	"errors"
	"os/exec"
	"runtime"
	"sync"
	"time"
)

// proc is a process this module started, in a process group of its own (Setpgid), so stopping
// it stops everything it started in turn (Chrome's helpers, ffmpeg's threads) and nothing else.
// Stage never stops a process by name or pattern: only the groups it made, by their id.
type proc struct {
	name string
	cmd  *exec.Cmd
	done chan struct{}
	err  error // the Wait error, once done is closed
}

// errNoProcessGroups: this platform cannot give a process a group of its own.
var errNoProcessGroups = errors.New("stage: recording needs Linux or macOS (process groups)")

// startProc starts cmd in its own process group and waits for it in the background.
func startProc(name string, cmd *exec.Cmd) (*proc, error) {
	if err := ownGroup(cmd); err != nil {
		return nil, err
	}
	p := &proc{name: name, cmd: cmd, done: make(chan struct{})}
	started := make(chan error, 1)
	go func() {
		// The parent-death signal (Linux) belongs to the thread that started the child: keep that
		// thread for as long as the child lives, so it is not sent early.
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()
		if err := cmd.Start(); err != nil {
			started <- err
			return
		}
		started <- nil
		p.err = cmd.Wait()
		close(p.done)
	}()
	if err := <-started; err != nil {
		return nil, err
	}
	return p, nil
}

// pid is the process id, which is also its group's id.
func (p *proc) pid() int { return p.cmd.Process.Pid }

// exited reports whether the process has ended.
func (p *proc) exited() bool {
	select {
	case <-p.done:
		return true
	default:
		return false
	}
}

// stop ends the process group: SIGTERM to the group, then SIGKILL to the group after grace. The
// group is killed once more after the leader exits, for any helper that outlived it.
func (p *proc) stop(grace time.Duration) {
	if p == nil {
		return
	}
	if !p.exited() {
		_ = signalGroup(p.pid(), false)
		select {
		case <-p.done:
		case <-time.After(grace):
			_ = signalGroup(p.pid(), true)
			select {
			case <-p.done:
			case <-time.After(10 * time.Second):
			}
		}
	}
	_ = signalGroup(p.pid(), true)
}

// tail keeps the last n bytes written to it: a process's output, for an error message.
type tail struct {
	mu  sync.Mutex
	n   int
	buf []byte
}

func newTail(n int) *tail { return &tail{n: n} }

func (t *tail) Write(b []byte) (int, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.buf = append(t.buf, b...)
	if len(t.buf) > t.n {
		t.buf = append([]byte{}, t.buf[len(t.buf)-t.n:]...)
	}
	return len(b), nil
}

func (t *tail) String() string {
	t.mu.Lock()
	defer t.mu.Unlock()
	return string(bytes.TrimSpace(t.buf))
}
