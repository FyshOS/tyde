package status

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

// airport -I on macOS 26 and earlier, trimmed to the lines we read.
const airportOutputAssociated = `     agrCtlRSSI: -35
     agrCtlNoise: -89
            state: running
              op mode: station
     lastTxRate: 1361
          SSID: My Home Network
      lastAssocStatus: 0
`

// airport -I while the radio is not joined to a network.
const airportOutputIdle = `     agrCtlRSSI: -127
            state: init
      lastAssocStatus: 0
`

// networksetup -getairportnetwork en0, macOS 27 with location access allowed.
const networksetupOutputAssociated = `Current Wi-Fi Network: My Home Network
`

// networksetup -getairportnetwork en0, macOS 27 with the name withheld. This is
// what a machine without location permission reports, and it exits 0.
const networksetupOutputIdle = `You are not associated with an AirPort network.
`

func TestParseAirportNetwork_Airport(t *testing.T) {
	assert.Equal(t, "My Home Network", parseAirportNetwork(airportOutputAssociated))
	assert.Equal(t, "", parseAirportNetwork(airportOutputIdle))
}

func TestParseAirportNetwork_Networksetup(t *testing.T) {
	assert.Equal(t, "My Home Network", parseAirportNetwork(networksetupOutputAssociated))
	assert.Equal(t, "", parseAirportNetwork(networksetupOutputIdle))
}

// A network name may contain spaces, and must not be trimmed away or split.
func TestParseAirportNetwork_Spacename(t *testing.T) {
	assert.Equal(t, "Café  Wifi 2.4G",
		parseAirportNetwork("          SSID: Café  Wifi 2.4G\n"))
	assert.Equal(t, "Café  Wifi 2.4G",
		parseAirportNetwork("Current Wi-Fi Network: Café  Wifi 2.4G\n"))
}

func TestParseAirportNetwork_Empty(t *testing.T) {
	assert.Equal(t, "", parseAirportNetwork(""))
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

func TestParseInterfaceUp(t *testing.T) {
	assert.True(t, parseInterfaceUp(ifconfigOutputUp))
	assert.False(t, parseInterfaceUp(ifconfigOutputDown))
	assert.False(t, parseInterfaceUp(""))
}

// A Wi-Fi link whose name cannot be read must not be reported as Ethernet,
// which is what happened on macOS 27 once airport was removed.
func TestNetworkName_WifiWithoutSSIDIsNotEthernet(t *testing.T) {
	if airportDevice() == "" || !wifiConnected() {
		t.Skip("no associated Wi-Fi port on this machine")
	}
	if name, _ := wifiNetwork(); name != "" {
		t.Skip("this machine reports the Wi-Fi network name")
	}

	n := &network{}
	assert.Equal(t, networkNameWifi, n.networkName())
}
