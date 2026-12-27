package knowledge

import (
	"bytes"
	"io"
)

func newBytesReader(b []byte) io.Reader {
	return bytes.NewReader(b)
}
