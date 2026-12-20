package status

import (
	"errors"
	"os"
	"strconv"
	"strings"
)

// readCPUTimes returns the busy and total time counted so far, summed over every core.
func readCPUTimes() (busy, total uint64, err error) {
	data, err := os.ReadFile("/proc/stat")
	if err != nil {
		return 0, 0, err
	}
	return parseCPUTimes(string(data))
}

// readMemoryUsage returns the share of memory in use, from 0 to 1.
func readMemoryUsage() (float32, error) {
	data, err := os.ReadFile("/proc/meminfo")
	if err != nil {
		return 0, err
	}
	return parseMemoryUsage(string(data))
}

// parseCPUTimes reads the aggregate "cpu" line of /proc/stat, which is:
// user nice system idle iowait irq softirq steal (guest times are within user).
func parseCPUTimes(stat string) (busy, total uint64, err error) {
	line, _, _ := strings.Cut(stat, "\n")
	fields := strings.Fields(line)
	if len(fields) < 5 || fields[0] != "cpu" {
		return 0, 0, errors.New("no cpu summary in stat")
	}

	fields = fields[1:]
	if len(fields) > 8 {
		fields = fields[:8]
	}
	for i, field := range fields {
		val, err := strconv.ParseUint(field, 10, 64)
		if err != nil {
			return 0, 0, err
		}

		total += val
		if i != 3 && i != 4 { // idle and iowait
			busy += val
		}
	}
	return busy, total, nil
}

func parseMemoryUsage(meminfo string) (float32, error) {
	var total, available uint64
	for _, line := range strings.Split(meminfo, "\n") {
		fields := strings.Fields(line)
		if len(fields) < 2 {
			continue
		}

		switch fields[0] {
		case "MemTotal:":
			total, _ = strconv.ParseUint(fields[1], 10, 64)
		case "MemAvailable:":
			available, _ = strconv.ParseUint(fields[1], 10, 64)
		}
	}

	if total == 0 || available > total {
		return 0, errors.New("no memory totals in meminfo")
	}
	return float32(total-available) / float32(total), nil
}

// readNetBytes returns the bytes received and sent so far, summed over every network interface.
func readNetBytes() (rx, tx uint64, err error) {
	data, err := os.ReadFile("/proc/net/dev")
	if err != nil {
		return 0, 0, err
	}
	rx, tx = parseNetBytes(string(data))
	return rx, tx, nil
}

// parseNetBytes sums the receive and transmit byte counts of /proc/net/dev, where
// each interface is "name: rxbytes (7 more receive fields) txbytes ...".
func parseNetBytes(dev string) (rx, tx uint64) {
	for _, line := range strings.Split(dev, "\n") {
		name, counts, found := strings.Cut(line, ":")
		if !found || strings.TrimSpace(name) == "lo" {
			continue
		}

		fields := strings.Fields(counts)
		if len(fields) < 9 {
			continue
		}
		in, _ := strconv.ParseUint(fields[0], 10, 64)
		out, _ := strconv.ParseUint(fields[8], 10, 64)
		rx += in
		tx += out
	}
	return rx, tx
}
