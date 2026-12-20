package rest

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"

	"github.com/brianvoe/gofakeit/v7"
)

var sipFakers = map[string]func() string{
	"Sip.bodyString": fakerSDP,
	"Sip.nameAddress": func() string {
		return fmt.Sprintf("<sip:%s@%s:%d>", fakerSIPUser(), gofakeit.IPv4Address(), fakerMessagingPort())
	},
}

func fakerSIPUser() string      { return strings.ToLower(gofakeit.LetterN(8)) }
func fakerMessagingPort() int64 { return int64(gofakeit.Number(1000, 9999)) }
func fakerRTPPort() int64       { return int64(40000 + 2*gofakeit.Number(0, 5000)) }
func fakerSIPCode(codes ...int64) func() int64 {
	return func() int64 { return codes[gofakeit.Number(0, len(codes)-1)] }
}

func fakerSDP() string {
	return fmt.Sprintf("v=0\no=%s %s 1 IN IP4 %s\ns=-\nc=IN IP4 %s\nt=0 0\nm=audio %d RTP/AVP 0\na=rtpmap:0 PCMU/8000",
		fakerSIPUser(), gofakeit.DigitN(10), gofakeit.IPv4Address(), gofakeit.IPv4Address(), fakerRTPPort())
}

func fakerSDPBytes() (any, int) {
	body := fakerSDP()
	values := make([]any, len(body))
	size := 2 // brackets
	for i, b := range []byte(body) {
		s := strconv.Itoa(int(b))
		values[i] = json.Number(s)
		size += len(s)
		if i != 0 {
			size++
		}
	}
	return values, size
}
