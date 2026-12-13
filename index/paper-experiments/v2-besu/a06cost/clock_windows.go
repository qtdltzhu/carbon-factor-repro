package a06cost

import (
	"fmt"
	"unsafe"

	"golang.org/x/sys/windows"
)

// QPC and its frequency are independent of the wall-clock timer quantum.
// Each measurement is the difference of two raw counter samples.
func newMeasurementClock() (measurementClock, error) {
	kernel := windows.NewLazySystemDLL("kernel32.dll")
	counter := kernel.NewProc("QueryPerformanceCounter")
	frequency := kernel.NewProc("QueryPerformanceFrequency")
	if err := counter.Find(); err != nil {
		return measurementClock{}, err
	}
	if err := frequency.Find(); err != nil {
		return measurementClock{}, err
	}
	var hz int64
	ok, _, err := frequency.Call(uintptr(unsafe.Pointer(&hz)))
	if ok == 0 || hz <= 0 {
		return measurementClock{}, fmt.Errorf("QueryPerformanceFrequency returned %d Hz: %v", hz, err)
	}
	read := func() int64 {
		var ticks int64
		ok, _, err := counter.Call(uintptr(unsafe.Pointer(&ticks)))
		if ok == 0 {
			panic(fmt.Sprintf("QueryPerformanceCounter failed: %v", err))
		}
		return ticks
	}
	return measurementClock{source: "QueryPerformanceCounter", hz: hz, read: read}, nil
}
