package stremio

import (
	"bytes"
	"io"
	"net/url"
)

// redactingWriter replaces secrets (as written and URL-encoded) in whole
// lines, so a secret split across two writes is still caught. Flush writes
// a last unfinished line.
type redactingWriter struct {
	w       io.Writer
	secrets []string
	pending []byte
}

func (r *redactingWriter) Write(p []byte) (int, error) {
	r.pending = append(r.pending, p...)
	if i := bytes.LastIndexByte(r.pending, '\n'); i >= 0 {
		if err := r.emit(r.pending[:i+1]); err != nil {
			return 0, err
		}
		r.pending = append([]byte(nil), r.pending[i+1:]...)
	}
	return len(p), nil
}

func (r *redactingWriter) Flush() error {
	if len(r.pending) == 0 {
		return nil
	}
	err := r.emit(r.pending)
	r.pending = nil
	return err
}

func (r *redactingWriter) emit(out []byte) error {
	for _, secret := range r.secrets {
		if secret == "" {
			continue
		}
		for _, form := range []string{secret, url.QueryEscape(secret)} {
			out = bytes.ReplaceAll(out, []byte(form), []byte("[redacted]"))
		}
	}
	_, err := r.w.Write(out)
	return err
}
