package turso

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
)

// Statement is one SQL statement and its positional arguments.
type Statement struct {
	SQL  string
	Args []any
}

type requestBody struct {
	Requests []request `json:"requests"`
}

type request struct {
	Type string         `json:"type"`
	Stmt *statementBody `json:"stmt,omitempty"`
}

type statementBody struct {
	SQL  string       `json:"sql"`
	Args []typedValue `json:"args"`
}

type typedValue struct {
	Type  string
	Value any
}

func (v typedValue) MarshalJSON() ([]byte, error) {
	if v.Type == "null" {
		return marshalNoEscape(struct {
			Type string `json:"type"`
		}{Type: "null"})
	}
	return marshalNoEscape(struct {
		Type  string `json:"type"`
		Value any    `json:"value"`
	}{Type: v.Type, Value: v.Value})
}

func marshalNoEscape(v any) ([]byte, error) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return nil, err
	}
	return bytes.TrimSuffix(buf.Bytes(), []byte("\n")), nil
}

// Result is one decoded execute result.
type Result struct {
	Cols []string
	Rows [][]any
}

func encodeValue(v any) (typedValue, error) {
	switch x := v.(type) {
	case nil:
		return typedValue{Type: "null"}, nil
	case string:
		return typedValue{Type: "text", Value: x}, nil
	case int:
		return typedValue{Type: "integer", Value: strconv.FormatInt(int64(x), 10)}, nil
	case int64:
		return typedValue{Type: "integer", Value: strconv.FormatInt(x, 10)}, nil
	case bool:
		n := int64(0)
		if x {
			n = 1
		}
		return typedValue{Type: "integer", Value: strconv.FormatInt(n, 10)}, nil
	default:
		return typedValue{}, fmt.Errorf("turso: unsupported argument type %T", v)
	}
}

func buildRequests(stmts []Statement) (requestBody, error) {
	reqs := make([]request, 0, len(stmts)+1)
	for _, stmt := range stmts {
		args := make([]typedValue, 0, len(stmt.Args))
		for _, arg := range stmt.Args {
			enc, err := encodeValue(arg)
			if err != nil {
				return requestBody{}, err
			}
			args = append(args, enc)
		}
		reqs = append(reqs, request{
			Type: "execute",
			Stmt: &statementBody{SQL: stmt.SQL, Args: args},
		})
	}
	reqs = append(reqs, request{Type: "close"})
	return requestBody{Requests: reqs}, nil
}

func decodeResults(body []byte) ([]Result, error) {
	var top struct {
		Results []json.RawMessage `json:"results"`
	}
	if err := json.Unmarshal(body, &top); err != nil || top.Results == nil {
		return nil, fmt.Errorf("turso: malformed pipeline response")
	}
	results := make([]Result, 0, len(top.Results))
	for _, raw := range top.Results {
		var entry struct {
			Type     string          `json:"type"`
			Response json.RawMessage `json:"response"`
			Error    *struct {
				Message string `json:"message"`
			} `json:"error"`
		}
		if err := json.Unmarshal(raw, &entry); err != nil {
			return nil, fmt.Errorf("turso: malformed pipeline result")
		}
		switch entry.Type {
		case "ok":
			var resp struct {
				Type   string          `json:"type"`
				Result json.RawMessage `json:"result"`
			}
			if err := json.Unmarshal(entry.Response, &resp); err != nil {
				return nil, fmt.Errorf("turso: malformed pipeline response")
			}
			if resp.Type == "close" {
				continue
			}
			if resp.Type != "execute" {
				return nil, fmt.Errorf("turso: unexpected response type %q", resp.Type)
			}
			var exec struct {
				Cols []struct {
					Name string `json:"name"`
				} `json:"cols"`
				Rows [][]json.RawMessage `json:"rows"`
			}
			if err := json.Unmarshal(resp.Result, &exec); err != nil {
				return nil, fmt.Errorf("turso: malformed execute result")
			}
			res := Result{Cols: make([]string, len(exec.Cols))}
			for i, c := range exec.Cols {
				res.Cols[i] = c.Name
			}
			for _, row := range exec.Rows {
				vals := make([]any, len(row))
				for i, cell := range row {
					v, err := decodeValue(cell)
					if err != nil {
						return nil, err
					}
					vals[i] = v
				}
				res.Rows = append(res.Rows, vals)
			}
			results = append(results, res)
		case "error":
			msg := "remote error"
			if entry.Error != nil && entry.Error.Message != "" {
				msg = entry.Error.Message
			}
			return nil, fmt.Errorf("turso: %s", cleanRemoteText(msg))
		default:
			return nil, fmt.Errorf("turso: unexpected result type %q", entry.Type)
		}
	}
	return results, nil
}

// cleanRemoteText strips control characters and caps length of remote text
// before it reaches a terminal.
func cleanRemoteText(s string) string {
	const maxLen = 512
	var b strings.Builder
	for _, r := range s {
		if b.Len() >= maxLen {
			b.WriteString("…")
			break
		}
		if r < 0x20 || r == 0x7f || (r >= 0x80 && r <= 0x9f) {
			b.WriteRune('?')
			continue
		}
		b.WriteRune(r)
	}
	return b.String()
}

func decodeValue(raw json.RawMessage) (any, error) {
	var obj struct {
		Type  string          `json:"type"`
		Value json.RawMessage `json:"value"`
	}
	if err := json.Unmarshal(raw, &obj); err != nil {
		return nil, fmt.Errorf("turso: malformed value")
	}
	if obj.Type == "null" {
		return nil, nil
	}
	switch obj.Type {
	case "text":
		var s string
		if err := json.Unmarshal(obj.Value, &s); err != nil {
			return nil, fmt.Errorf("turso: invalid text value")
		}
		return s, nil
	case "integer":
		var s string
		if err := json.Unmarshal(obj.Value, &s); err == nil {
			n, err := strconv.ParseInt(s, 10, 64)
			if err != nil {
				return nil, fmt.Errorf("turso: invalid integer value")
			}
			return n, nil
		}
		var n int64
		if err := json.Unmarshal(obj.Value, &n); err != nil {
			return nil, fmt.Errorf("turso: invalid integer value")
		}
		return n, nil
	default:
		return nil, nil
	}
}
