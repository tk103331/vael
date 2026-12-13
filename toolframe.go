package main

import (
	"bytes"
	"strconv"
)

// LSP and DAP both frame JSON by its byte length.
func frame(data []byte) string {
	return "Content-Length: " + strconv.Itoa(len(data)) + "\r\n\r\n" + string(data)
}

// Each reader owns its partial header or body. Dispatch consumes the body
// synchronously before the reader advances to the next frame.
type toolFrames struct {
	buffer []byte
	length int
}

func (f *toolFrames) feed(data string, dispatch func([]byte)) {
	f.buffer = append(f.buffer, data...)
	for len(f.buffer) > 0 {
		if f.length == 0 {
			length, rest := frameHeader(f.buffer)
			if length <= 0 {
				return
			}
			f.length, f.buffer = length, rest
		}
		if len(f.buffer) < f.length {
			return
		}
		dispatch(f.buffer[:f.length])
		f.buffer, f.length = f.buffer[f.length:], 0
	}
	f.buffer = nil
}

// Stop at the first blank line. Delve can use LF instead of CRLF.
func frameHeader(data []byte) (int, []byte) {
	length := 0
	for {
		line, rest, ok := bytes.Cut(data, []byte("\n"))
		if !ok {
			return 0, nil
		}
		line = bytes.TrimSuffix(line, []byte("\r"))
		if len(line) == 0 {
			return length, rest
		}
		key, value, ok := bytes.Cut(line, []byte(":"))
		if ok && bytes.EqualFold(bytes.TrimSpace(key), []byte("Content-Length")) {
			n, err := strconv.Atoi(string(bytes.TrimSpace(value)))
			if err != nil {
				return 0, nil
			}
			length = n
		}
		data = rest
	}
}
