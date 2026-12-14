package power

import (
	"fmt"
	"runtime"
	"sync"
	"syscall"
)

const (
	esSystemRequired = 0x00000001
	esContinuous     = 0x80000000
)

var setThreadExecutionState = syscall.NewLazyDLL("kernel32.dll").NewProc("SetThreadExecutionState")

// windows holds the request on a thread of its own: Windows ties it to the
// thread that made it, and goroutines move between threads.
type windows struct {
	mu   sync.Mutex
	stop chan struct{}
	done chan struct{}
}

func New() Inhibitor { return &windows{} }

func (w *windows) Hold() error {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.stop != nil {
		return nil
	}
	stop, done, res := make(chan struct{}), make(chan struct{}), make(chan error, 1)
	go func() {
		defer close(done)
		runtime.LockOSThread()
		// Not unlocked on purpose: the thread ends with the goroutine, and
		// with it any request left.
		if r, _, _ := setThreadExecutionState.Call(esContinuous | esSystemRequired); r == 0 {
			res <- fmt.Errorf("windows refused to keep the device awake")
			return
		}
		res <- nil
		<-stop
		setThreadExecutionState.Call(esContinuous)
	}()
	if err := <-res; err != nil {
		return err
	}
	w.stop, w.done = stop, done
	return nil
}

func (w *windows) Release() error {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.stop != nil {
		close(w.stop)
		<-w.done
		w.stop, w.done = nil, nil
	}
	return nil
}
