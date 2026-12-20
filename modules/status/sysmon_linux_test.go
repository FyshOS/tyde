package status

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestParseCPUTimes(t *testing.T) {
	busy, total, err := parseCPUTimes("cpu  100 10 50 800 20 5 15 0 7 3\ncpu0 50 5 25 400 10 2 8 0 0 0\n")
	assert.NoError(t, err)
	assert.Equal(t, uint64(180), busy)
	assert.Equal(t, uint64(1000), total)

	_, _, err = parseCPUTimes("intr 1 2 3\n")
	assert.Error(t, err)
}

func TestParseMemoryUsage(t *testing.T) {
	used, err := parseMemoryUsage("MemTotal:       16000 kB\nMemFree:         1000 kB\nMemAvailable:    4000 kB\n")
	assert.NoError(t, err)
	assert.Equal(t, float32(0.75), used)

	_, err = parseMemoryUsage("MemFree: 1000 kB\n")
	assert.Error(t, err)
}

func TestParseNetBytes(t *testing.T) {
	dev := `Inter-|   Receive                                                |  Transmit
 face |bytes    packets errs drop fifo frame compressed multicast|bytes    packets errs drop fifo colls carrier compressed
    lo:    5000      50    0    0    0     0          0         0     5000      50    0    0    0     0       0          0
wlan0:    1000      10    0    0    0     0          0         0      200       5    0    0    0     0       0          0
  eth0:     300       3    0    0    0     0          0         0       40       1    0    0    0     0       0          0
`
	rx, tx := parseNetBytes(dev)
	assert.Equal(t, uint64(1300), rx)
	assert.Equal(t, uint64(240), tx)
}
