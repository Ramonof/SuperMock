package rest

import (
	"crypto/md5"
	"fmt"
	"net/netip"

	"github.com/brianvoe/gofakeit/v7"
)

// UUIDv3 uses MD5 over a name, with the UUID version and variant bits set.
func fakerUUIDv3() string {
	sum := md5.Sum([]byte(gofakeit.UUID()))
	sum[6] = sum[6]&0x0f | 0x30
	sum[8] = sum[8]&0x3f | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", sum[:4], sum[4:6], sum[6:8], sum[8:10], sum[10:])
}

func fakerPrivateIPv4() string {
	b := [4]byte{10, gofakeit.Uint8(), gofakeit.Uint8(), gofakeit.Uint8()}
	switch gofakeit.Number(0, 2) {
	case 1:
		b[0], b[1] = 172, 16+b[1]%16
	case 2:
		b[0], b[1] = 192, 168
	}
	return netip.AddrFrom4(b).String()
}

var fakerSpecialIPv4 = []netip.Prefix{
	netip.MustParsePrefix("0.0.0.0/8"), netip.MustParsePrefix("100.64.0.0/10"),
	netip.MustParsePrefix("192.0.0.0/24"), netip.MustParsePrefix("192.0.2.0/24"),
	netip.MustParsePrefix("192.88.99.0/24"), netip.MustParsePrefix("198.18.0.0/15"),
	netip.MustParsePrefix("198.51.100.0/24"), netip.MustParsePrefix("203.0.113.0/24"),
	netip.MustParsePrefix("240.0.0.0/4"),
}

func fakerRoutableIPv4(ip netip.Addr) bool {
	if !ip.Is4() || !ip.IsGlobalUnicast() || ip.IsPrivate() {
		return false
	}
	for _, prefix := range fakerSpecialIPv4 {
		if prefix.Contains(ip) {
			return false
		}
	}
	return true
}

func fakerPublicIPv4() string {
	for {
		ip := netip.AddrFrom4([4]byte{gofakeit.Uint8(), gofakeit.Uint8(), gofakeit.Uint8(), gofakeit.Uint8()})
		if fakerRoutableIPv4(ip) {
			return ip.String()
		}
	}
}
