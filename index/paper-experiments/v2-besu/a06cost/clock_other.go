//go:build !windows

package a06cost

import "time"

func newMeasurementClock() (measurementClock, error) {
	origin := time.Now()
	return measurementClock{source: "Go monotonic elapsed", hz: 1_000_000_000,
		read: func() int64 { return time.Since(origin).Nanoseconds() }}, nil
}
