package pc

import (
	"encoding/binary"
	"net/netip"
	"syscall"
)

// sock is one TCP connection with the bytes it has moved so far.
type sock struct {
	inode, uid uint32
	rx, tx     uint64
}

const (
	netlinkSockDiag  = 4
	sockDiagByFamily = 20
	inetDiagInfo     = 2
	diagMsgLen       = 72
	// Offsets in struct tcp_info.
	offAcked, offReceived = 120, 128
)

// tcpSocks asks the kernel for every TCP connection that leaves this PC. UDP
// keeps no byte counts, so HTTP/3 and calls are not in here.
func tcpSocks() ([]sock, error) {
	fd, err := syscall.Socket(syscall.AF_NETLINK, syscall.SOCK_DGRAM|syscall.SOCK_CLOEXEC, netlinkSockDiag)
	if err != nil {
		return nil, err
	}
	defer syscall.Close(fd)
	tv := syscall.Timeval{Sec: 1}
	if err := syscall.SetsockoptTimeval(fd, syscall.SOL_SOCKET, syscall.SO_RCVTIMEO, &tv); err != nil {
		return nil, err
	}
	var out []sock
	buf := make([]byte, 256<<10)
	for _, family := range []byte{syscall.AF_INET, syscall.AF_INET6} {
		req := make([]byte, syscall.NLMSG_HDRLEN+56)
		binary.NativeEndian.PutUint32(req[0:], uint32(len(req)))
		binary.NativeEndian.PutUint16(req[4:], sockDiagByFamily)
		binary.NativeEndian.PutUint16(req[6:], syscall.NLM_F_REQUEST|syscall.NLM_F_DUMP)
		body := req[syscall.NLMSG_HDRLEN:]
		body[0], body[1], body[2] = family, syscall.IPPROTO_TCP, 1<<(inetDiagInfo-1)
		// All states but TIME_WAIT (6) and LISTEN (10): those move no data.
		binary.NativeEndian.PutUint32(body[4:], 0xfff&^(1<<6|1<<10))
		if err := syscall.Sendto(fd, req, 0, &syscall.SockaddrNetlink{Family: syscall.AF_NETLINK}); err != nil {
			return nil, err
		}
		for done := false; !done; {
			n, _, err := syscall.Recvfrom(fd, buf, 0)
			if err != nil {
				return nil, err
			}
			msgs, err := syscall.ParseNetlinkMessage(buf[:n])
			if err != nil {
				return nil, err
			}
			for _, m := range msgs {
				if m.Header.Type == syscall.NLMSG_DONE || m.Header.Type == syscall.NLMSG_ERROR {
					done = true
					break
				}
				if s, ok := parseDiag(m.Data); ok {
					out = append(out, s)
				}
			}
		}
	}
	return out, nil
}

func parseDiag(b []byte) (sock, bool) {
	if len(b) < diagMsgLen || local(b) {
		return sock{}, false
	}
	s := sock{uid: binary.NativeEndian.Uint32(b[64:]), inode: binary.NativeEndian.Uint32(b[68:])}
	for a := b[diagMsgLen:]; len(a) >= 4; {
		size := int(binary.NativeEndian.Uint16(a))
		if size < 4 || size > len(a) {
			break
		}
		if v := a[4:size]; binary.NativeEndian.Uint16(a[2:]) == inetDiagInfo && len(v) >= offReceived+8 {
			s.tx = binary.NativeEndian.Uint64(v[offAcked:])
			s.rx = binary.NativeEndian.Uint64(v[offReceived:])
		}
		a = a[min(len(a), (size+3)&^3):]
	}
	return s, s.inode != 0
}

// local tells whether both ends of a connection are on this PC.
func local(b []byte) bool {
	src, dst := b[8:24], b[24:40]
	var from, to netip.Addr
	if b[0] == syscall.AF_INET {
		from, to = netip.AddrFrom4([4]byte(src[:4])), netip.AddrFrom4([4]byte(dst[:4]))
	} else {
		from, to = netip.AddrFrom16([16]byte(src)).Unmap(), netip.AddrFrom16([16]byte(dst)).Unmap()
	}
	return to.IsLoopback() || from == to
}
