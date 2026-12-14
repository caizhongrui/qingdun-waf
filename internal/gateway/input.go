package gateway

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
	"net/url"
	"qingdun/internal/policy"
	"slices"
	"strings"
	"unicode/utf8"
)

func validPairs(text string) (url.Values, bool) {
	v, err := url.ParseQuery(text)
	if err != nil {
		return nil, false
	}
	n := 0
	for k, vs := range v {
		n += len(vs)
		if !utf8.ValidString(k) || strings.ContainsRune(k, 0) || len(vs) != 1 || n > 512 {
			return nil, false
		}
		for _, t := range vs {
			if !utf8.ValidString(t) || strings.ContainsRune(t, 0) {
				return nil, false
			}
		}
	}
	return v, true
}
func parseJSON(b []byte) (map[string]string, error) {
	in := json.NewDecoder(bytes.NewReader(b))
	in.UseNumber()
	out := map[string]string{}
	left := 2048
	bad := errors.New("JSON 格式、深度或键名无效")
	var walk func(int, string) error
	walk = func(depth int, key string) error {
		left--
		if depth > 32 || left < 0 {
			return bad
		}
		t, err := in.Token()
		if err != nil {
			return bad
		}
		switch v := t.(type) {
		case json.Delim:
			if v != '[' && v != '{' {
				return bad
			}
			seen := map[string]bool{}
			for in.More() {
				name := ""
				if v == '{' {
					a, e := in.Token()
					k, ok := a.(string)
					if !ok || e != nil || seen[k] || strings.ContainsRune(k, 0) {
						return bad
					}
					seen[k] = true
					name = k
				}
				if err = walk(depth+1, name); err != nil {
					return err
				}
			}
			if _, err = in.Token(); err != nil {
				return bad
			}
		case string:
			if depth == 1 && key != "" {
				out[key] = v
			}
		case json.Number:
			if depth == 1 && key != "" {
				out[key] = v.String()
			}
		case bool:
			if depth == 1 && key != "" {
				if v {
					out[key] = "true"
				} else {
					out[key] = "false"
				}
			}
		}
		return nil
	}
	if !utf8.Valid(b) || walk(0, "") != nil {
		return nil, bad
	}
	if _, err := in.Token(); err != io.EOF {
		return nil, bad
	}
	return out, nil
}
func readBody(r *http.Request, s *Site, rt *route, v *policy.Input) ([]byte, string, int) {
	limit := int64(rt.Limit) * 1024
	if r.ContentLength > limit {
		return nil, "", 413
	}
	if len(r.Header.Values("Content-Type")) > 1 || len(r.Trailer) > 0 {
		return nil, "", 400
	}
	if r.Header.Get("Content-Encoding") != "" || r.Header.Get("Upgrade") != "" || strings.Contains(r.Header.Get("Accept"), "text/event-stream") {
		return nil, "", 415
	}
	b, err := io.ReadAll(io.LimitReader(r.Body, limit+1))
	if err != nil || len(r.Trailer) != 0 {
		return nil, "", 400
	}
	if int64(len(b)) > limit {
		return nil, "", 413
	}
	if len(b) == 0 {
		return nil, "none", 0
	}
	ct, params, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || !slices.Contains(s.Media(), ct) || !strings.HasPrefix(strings.ToLower(r.Header.Get("Content-Type")), ct) {
		return nil, "", 415
	}
	for name, value := range params {
		if name != "charset" || !strings.EqualFold(value, "utf-8") {
			return nil, "", 415
		}
	}
	if ct == "application/json" {
		v.JSON, err = parseJSON(b)
		if err != nil {
			return nil, ct, 400
		}
	} else if _, ok := validPairs(string(b)); !ok {
		return nil, ct, 400
	}
	return b, ct, 0
}
