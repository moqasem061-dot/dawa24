package ui

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net/url"
)

func decodeSignalJSON(body []byte) (url.Values, error) {
	decoder := json.NewDecoder(bytes.NewReader(body))
	decoder.UseNumber()
	start, err := decoder.Token()
	if err != nil || start != json.Delim('{') {
		return nil, errors.New("invalid signal")
	}
	values := url.Values{}
	seen := map[string]bool{}
	for decoder.More() {
		token, err := decoder.Token()
		if err != nil {
			return nil, errors.New("invalid signal")
		}
		key, ok := token.(string)
		if !ok || seen[key] {
			return nil, errors.New("duplicate signal field")
		}
		seen[key] = true
		var value any
		if err := decoder.Decode(&value); err != nil {
			return nil, errors.New("invalid signal")
		}
		if key == "invoice" {
			continue
		} // provider metadata is never payment evidence
		switch scalar := value.(type) {
		case string:
			values.Set(key, scalar)
		case json.Number:
			values.Set(key, string(scalar))
		case bool:
			if scalar {
				values.Set(key, "1")
			} else {
				values.Set(key, "0")
			}
		default:
			return nil, errors.New("non-scalar signal field")
		}
	}
	if _, err := decoder.Token(); err != nil {
		return nil, errors.New("invalid signal")
	}
	if _, err := decoder.Token(); err != io.EOF {
		return nil, errors.New("trailing signal data")
	}
	return values, nil
}
