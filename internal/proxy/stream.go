package proxy

import (
	"bytes"
	"io"
	"net/http"
)

func streamAndCapture(dst http.ResponseWriter, src io.Reader) ([]byte, error) {
	flusher, _ := dst.(http.Flusher)
	buf := bytes.NewBuffer(make([]byte, 0, 64*1024))
	chunk := make([]byte, 32*1024)

	for {
		n, err := src.Read(chunk)
		if n > 0 {
			part := chunk[:n]
			if _, wErr := dst.Write(part); wErr != nil {
				return buf.Bytes(), wErr
			}
			_, _ = buf.Write(part)
			if flusher != nil {
				flusher.Flush()
			}
		}
		if err != nil {
			if err == io.EOF {
				return buf.Bytes(), nil
			}
			return buf.Bytes(), err
		}
	}
}
