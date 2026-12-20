//go:build !linux

package status

import "errors"

var errNoSysMonitor = errors.New("system monitor is not supported on this platform")

func readCPUTimes() (busy, total uint64, err error) {
	return 0, 0, errNoSysMonitor
}

func readMemoryUsage() (float32, error) {
	return 0, errNoSysMonitor
}

func readNetBytes() (rx, tx uint64, err error) {
	return 0, 0, errNoSysMonitor
}
