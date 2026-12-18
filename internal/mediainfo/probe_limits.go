package mediainfo

import (
	"bytes"
	"errors"
	"io"
	"os"
	"strings"
)

type boundedBuffer struct {
	buffer bytes.Buffer
	limit  int
	err    error
}

func (buffer *boundedBuffer) Write(value []byte) (int, error) {
	remaining := buffer.limit - buffer.buffer.Len()
	if remaining <= 0 {
		buffer.err = ErrOutputLimit
		return 0, buffer.err
	}
	if len(value) > remaining {
		written, _ := buffer.buffer.Write(value[:remaining])
		buffer.err = ErrOutputLimit
		return written, buffer.err
	}
	return buffer.buffer.Write(value)
}

func (buffer *boundedBuffer) Bytes() []byte { return buffer.buffer.Bytes() }

// zeroFilled reports whether the file's first zeroFillProbeBytes (or the whole
// file, if shorter) are all zero. A read error is not evidence either way.
func zeroFilled(file *os.File) bool {
	buffer := make([]byte, zeroFillProbeBytes)
	n, err := file.ReadAt(buffer, 0)
	if n == 0 || (err != nil && !errors.Is(err, io.EOF)) {
		return false
	}
	for _, b := range buffer[:n] {
		if b != 0 {
			return false
		}
	}
	return true
}

// invalidContainer reports whether ffprobe's error output says the input is
// not a media container, and not that reading it failed.
func invalidContainer(stderr []byte) bool {
	text := string(stderr)
	return strings.Contains(text, "Invalid data found when processing input") && !strings.Contains(text, "Input/output error")
}
