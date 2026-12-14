package power

import (
	"syscall"
	"testing"
	"time"
	"unsafe"
)

// required asks Windows whether anything on this device is asking it to stay
// awake. Other programs can be too, so the test only runs when none is.
func required(t *testing.T) bool {
	t.Helper()
	const systemExecutionState = 16
	var state uint32
	r, _, _ := syscall.NewLazyDLL("powrprof.dll").NewProc("CallNtPowerInformation").
		Call(systemExecutionState, 0, 0, uintptr(unsafe.Pointer(&state)), unsafe.Sizeof(state))
	if r != 0 {
		t.Skipf("CallNtPowerInformation: %#x", r)
	}
	return state&esSystemRequired != 0
}

func TestWindowsStaysAwake(t *testing.T) {
	if required(t) {
		t.Skip("something else keeps this device awake")
	}
	w := New()
	for range 2 {
		if err := w.Hold(); err != nil {
			t.Fatal(err)
		}
	}
	time.Sleep(50 * time.Millisecond)
	if !required(t) {
		t.Error("Windows may still sleep")
	}
	w.Release()
	w.Release()
	time.Sleep(50 * time.Millisecond)
	if required(t) {
		t.Error("the request outlived Release")
	}
}
