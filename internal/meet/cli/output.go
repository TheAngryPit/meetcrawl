package cli

import (
	"encoding/json"
	"fmt"
	"io"
)

type Envelope struct {
	OK     bool   `json:"ok"`
	Result any    `json:"result,omitempty"`
	Error  string `json:"error,omitempty"`
}

func writeJSON(w io.Writer, value any) error {
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	return enc.Encode(value)
}

func writeEnvelope(w io.Writer, value any) error {
	return writeJSON(w, Envelope{OK: true, Result: value})
}

func writeErrorJSON(w io.Writer, err error) error {
	return writeJSON(w, Envelope{OK: false, Error: err.Error()})
}

func (flags GlobalFlags) reportError(w io.Writer, err error) error {
	if flags.JSON {
		_ = writeErrorJSON(w, err)
	}
	return err
}

func printKV(w io.Writer, key string, value any) {
	fmt.Fprintf(w, "%s: %v\n", key, value)
}
