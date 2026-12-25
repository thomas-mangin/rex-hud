package main

import (
	"encoding/binary"
	"net"
	"strings"
	"syscall"
)

// Offsets in struct if_msghdr2, from <net/if.h> and <net/if_var.h>. It is read
// directly because the usual libraries run netstat for every reading.
const (
	netRTIfList2 = 6    // NET_RT_IFLIST2
	rtmIfInfo2   = 0x12 // RTM_IFINFO2
	offIndex     = 12
	offInBytes   = 96
	offOutBytes  = 104
	ifMsgLen     = 112
)

// netBytes returns the bytes received and sent by the physical interfaces
// (en0, en1...). Tunnels are left out: their traffic goes through these too.
func netBytes() (in, out uint64, err error) {
	ifaces, err := net.Interfaces()
	if err != nil {
		return 0, 0, err
	}
	physical := map[int]bool{}
	for _, i := range ifaces {
		physical[i.Index] = strings.HasPrefix(i.Name, "en")
	}
	rib, err := syscall.RouteRIB(netRTIfList2, 0)
	if err != nil {
		return 0, 0, err
	}
	for len(rib) >= 4 {
		n := int(binary.LittleEndian.Uint16(rib))
		if n < 4 || n > len(rib) {
			break
		}
		msg := rib[:n]
		rib = rib[n:]
		if msg[3] != rtmIfInfo2 || n < ifMsgLen {
			continue
		}
		if physical[int(binary.LittleEndian.Uint16(msg[offIndex:]))] {
			in += binary.LittleEndian.Uint64(msg[offInBytes:])
			out += binary.LittleEndian.Uint64(msg[offOutBytes:])
		}
	}
	return in, out, nil
}
