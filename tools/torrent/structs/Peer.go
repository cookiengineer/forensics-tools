package structs

import "net"
import "strconv"

type Peer struct {
	IP   net.IP
	Port uint16
}

func (peer Peer) Addr() string {

	if peer.IP == nil || peer.Port == 0 {
		return ""
	}

	return net.JoinHostPort(peer.IP.String(), strconv.Itoa(int(peer.Port)))

}

func (peer Peer) String() string {

	return peer.Addr()

}
