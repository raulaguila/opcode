package tools

import (
	"bytes"
	"encoding/json"
	"io"
)

// MarshalRedacted masks individual JSON strings, including escaped credentials.
// Never run a multiline match across fields or round-trip numbers through floats.
func MarshalRedacted(value any) ([]byte, error) {
	raw, err := json.Marshal(value)
	if err != nil {
		return nil, err
	}
	redactor := newCredentialRedactor(credentialValues())
	if !redactor.needsRedaction(raw) {
		return raw, nil
	}

	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var out bytes.Buffer
	last := 0
	for {
		start := int(dec.InputOffset())
		token, err := dec.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, err
		}
		original, ok := token.(string)
		if !ok {
			continue
		}
		masked := redactor.Redact(original)
		if exposedToken.MatchString(masked) {
			masked = exposedToken.ReplaceAllLiteralString(masked, "[redacted]")
		}
		if masked == original {
			continue
		}
		end := int(dec.InputOffset())
		// InputOffset can precede a separating comma or colon.
		start += bytes.IndexByte(raw[start:end], '"')
		out.Write(raw[last:start])
		replacement, _ := json.Marshal(masked)
		out.Write(replacement)
		last = end
	}
	out.Write(raw[last:])
	return out.Bytes(), nil
}

func (r *credentialRedactor) needsRedaction(raw []byte) bool {
	for _, secret := range r.representations {
		if bytes.Contains(raw, []byte(secret)) {
			return true
		}
	}
	// An escape (e.g. a newline) can conceal the word boundary before a token.
	return bytes.IndexByte(raw, '\\') >= 0 || exposedToken.Match(raw)
}
