package status

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

// networksetup -getairportnetwork en0 on macOS when location access is allowed.
const networksetupOutputAssociated = `Current Wi-Fi Network: My Home Network
`

// networksetup -getairportnetwork en0 on macOS with the name withheld. This is
// what a machine without location permission reports, and it exits 0.
const networksetupOutputIdle = `You are not associated with an AirPort network.
`

func TestParseMacOSWifiNetwork(t *testing.T) {
	assert.Equal(t, "My Home Network", parseMacOSWifiNetwork(networksetupOutputAssociated))
	assert.Equal(t, "", parseMacOSWifiNetwork(networksetupOutputIdle))
}

// A network name may contain spaces, and must not be trimmed away or split.
func TestParseMacOSWifiNetwork_Spacename(t *testing.T) {
	assert.Equal(t, "Café  Wifi 2.4G",
		parseMacOSWifiNetwork("Current Wi-Fi Network: Café  Wifi 2.4G\n"))
}

func TestParseMacOSWifiNetwork_Empty(t *testing.T) {
	assert.Equal(t, "", parseMacOSWifiNetwork(""))
}

func TestParseMacOSWifiDevice(t *testing.T) {
	out := "Hardware Port: Ethernet\nDevice: en5\n\nHardware Port: Wi-Fi\nDevice: en0\n"
	assert.Equal(t, "en0", parseMacOSWifiDevice(out))
	assert.Equal(t, "", parseMacOSWifiDevice("Hardware Port: Ethernet\nDevice: en5\n"))
}

// ifconfig <device> for an associated Wi-Fi port.
const ifconfigOutputUp = `en0: flags=8863<UP,BROADCAST,SMART,RUNNING,SIMPLEX,MULTICAST> mtu 1500
	options=6460<TSO4,TSO6,CHANNEL_IO,PARTIAL_CSUM,ZEROINVERT_CSUM>
	ether 70:13:84:ed:af:f5
	inet6 fe80::1c2b:3e4d:5f6a:7b8c%en0 prefixlen 64 secured scopeid 0xb
	inet 192.168.0.106 netmask 0xffffff00 broadcast 192.168.0.255
	nd6 options=201<PERFORMNUD,DAD>
	media: autoselect
	status: active
`

// ifconfig <device> for a Wi-Fi port with the radio on but not joined.
const ifconfigOutputDown = `en0: flags=8863<UP,BROADCAST,SMART,RUNNING,SIMPLEX,MULTICAST> mtu 1500
	options=6460<TSO4,TSO6,CHANNEL_IO,PARTIAL_CSUM,ZEROINVERT_CSUM>
	ether 70:13:84:ed:af:f5
	nd6 options=201<PERFORMNUD,DAD>
	media: autoselect
	status: inactive
`

func TestParseMacOSInterfaceUp(t *testing.T) {
	assert.True(t, parseMacOSInterfaceUp(ifconfigOutputUp))
	assert.False(t, parseMacOSInterfaceUp(ifconfigOutputDown))
	assert.False(t, parseMacOSInterfaceUp(""))
}

// A Wi-Fi link whose name cannot be read must not be reported as Ethernet,
// which is what happened on macOS 27 once airport was removed.
func TestNetworkName_WifiWithoutSSIDIsNotEthernet(t *testing.T) {
	if macOSWifiDevice() == "" || !macOSWifiConnected() {
		t.Skip("no associated Wi-Fi port on this machine")
	}
	if name, _ := macOSWifiName(); name != "" {
		t.Skip("this machine reports the Wi-Fi network name")
	}

	n := &network{}
	assert.Equal(t, networkNameWifi, n.networkName())
}
