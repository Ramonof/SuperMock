package rest

import (
	"bytes"
	"compress/flate"
	"encoding/base64"
	"errors"
	"io"
	"strings"
)

func (r *templateRenderer) inflateText(call *templateHelperCall, scope []loopItem, limit int) (string, error) {
	input, err := r.textArgument(call.args[0], scope)
	if err != nil {
		return "", err
	}
	if len(input) > maxTemplateOutput {
		return "", errors.New("base64Inflate input exceeds size limit")
	}
	encoding := base64.StdEncoding
	if !strings.HasSuffix(input, "=") {
		encoding = base64.RawStdEncoding
	}
	compressed, err := encoding.DecodeString(input)
	if err != nil {
		return "", errors.New("base64Inflate requires base64 input")
	}
	src := bytes.NewReader(compressed)
	reader := flate.NewReader(src)
	defer reader.Close()
	// Bound repeated inflations even when an enclosing expression discards its output.
	r.steps += 1 + len(input)/1024
	if r.steps >= 65536 {
		return "", errors.New("base64Inflate work limit exceeded")
	}
	budget := min(limit, (65536-r.steps)*1024)
	data, err := io.ReadAll(io.LimitReader(reader, int64(budget)+1))
	if err != nil {
		return "", errors.New("invalid DEFLATE stream")
	}
	if len(data) > budget {
		return "", errors.New("base64Inflate output exceeds limit")
	}
	if src.Len() != 0 {
		return "", errors.New("trailing data after DEFLATE stream")
	}
	r.steps += len(data) / 1024
	output := strings.ToValidUTF8(string(data), "�")
	if len(output) > limit {
		return "", errors.New("decoded text exceeds size limit")
	}
	return output, nil
}
