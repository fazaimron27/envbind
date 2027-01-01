package turso

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestResolveConfig(t *testing.T) {
	env := map[string]string{"TURSO_DATABASE_URL": " libsql://db.turso.io ", "TURSO_AUTH_TOKEN": " tok "}
	cfg, err := ResolveConfig(func(k string) string { return env[k] })
	if err != nil || cfg.URL != "https://db.turso.io" || cfg.AuthToken != "tok" {
		t.Fatalf("cfg=%+v err=%v", cfg, err)
	}
	if _, err := ResolveConfig(func(string) string { return "" }); err == nil {
		t.Fatal("want error for missing URL")
	}
	envHTTP := map[string]string{"TURSO_DATABASE_URL": "http://db.example.com", "TURSO_AUTH_TOKEN": "tok"}
	if _, err := ResolveConfig(func(k string) string { return envHTTP[k] }); err == nil || !strings.Contains(err.Error(), "https") {
		t.Fatalf("plain http accepted: %v", err)
	}
	envLocal := map[string]string{"TURSO_DATABASE_URL": "http://127.0.0.1:8080", "TURSO_AUTH_TOKEN": "tok"}
	if _, err := ResolveConfig(func(k string) string { return envLocal[k] }); err != nil {
		t.Fatalf("localhost http rejected: %v", err)
	}
	envNoScheme := map[string]string{"TURSO_DATABASE_URL": "db.example.com", "TURSO_AUTH_TOKEN": "tok"}
	if _, err := ResolveConfig(func(k string) string { return envNoScheme[k] }); err == nil {
		t.Fatal("scheme-less URL accepted")
	}
	if _, err := ResolveConfig(func(k string) string {
		if k == "TURSO_DATABASE_URL" {
			return "https://x"
		}
		return ""
	}); err == nil {
		t.Fatal("want error for missing token")
	}
}

type wireReq struct {
	Requests []struct {
		Type string `json:"type"`
		Stmt *struct {
			SQL  string `json:"sql"`
			Args []struct {
				Type  string `json:"type"`
				Value any    `json:"value"`
			} `json:"args"`
		} `json:"stmt"`
	} `json:"requests"`
}

func okResponse(cols []string, rows [][]any) []byte {
	colObjs := make([]map[string]string, len(cols))
	for i, c := range cols {
		colObjs[i] = map[string]string{"name": c}
	}
	wireRows := make([][]any, len(rows))
	for i, row := range rows {
		wireRows[i] = make([]any, len(row))
		for j, v := range row {
			switch x := v.(type) {
			case nil:
				wireRows[i][j] = map[string]any{"type": "null"}
			case int64:
				wireRows[i][j] = map[string]any{"type": "integer", "value": json.Number(strings.TrimSpace(jsonInt(x)))}
			case string:
				wireRows[i][j] = map[string]any{"type": "text", "value": x}
			}
		}
	}
	result, _ := json.Marshal(map[string]any{
		"results": []any{
			map[string]any{"type": "ok", "response": map[string]any{
				"type": "execute", "result": map[string]any{"cols": colObjs, "rows": wireRows},
			}},
			map[string]any{"type": "ok", "response": map[string]any{"type": "close"}},
		},
	})
	return result
}

func jsonInt(n int64) string {
	b, _ := json.Marshal(n)
	return string(b)
}

func TestExecuteSendsAuthAndDecodes(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v2/pipeline" || r.Header.Get("Authorization") != "Bearer tok" {
			t.Errorf("path=%q auth=%q", r.URL.Path, r.Header.Get("Authorization"))
		}
		var req wireReq
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Errorf("decode: %v", err)
		}
		if len(req.Requests) != 2 || req.Requests[0].Stmt.SQL != "SELECT a, b FROM t WHERE x = ?" {
			t.Errorf("request = %+v", req.Requests)
		}
		if len(req.Requests[0].Stmt.Args) != 2 || req.Requests[0].Stmt.Args[0].Value != "v" || req.Requests[0].Stmt.Args[1].Value != "7" {
			t.Errorf("args = %+v", req.Requests[0].Stmt.Args)
		}
		w.Write(okResponse([]string{"a", "b"}, [][]any{{"hello", int64(7)}}))
	}))
	defer srv.Close()
	c := NewClient(Config{URL: srv.URL, AuthToken: "tok"})
	res, err := c.Execute(context.Background(), []Statement{{SQL: "SELECT a, b FROM t WHERE x = ?", Args: []any{"v", 7}}})
	if err != nil {
		t.Fatal(err)
	}
	if len(res) != 1 || len(res[0].Rows) != 1 || res[0].Rows[0][0] != "hello" || res[0].Rows[0][1] != int64(7) {
		t.Fatalf("result = %+v", res)
	}
}

func TestExecuteErrors(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"results":[{"type":"error","error":{"message":"boom"}}]}`))
	}))
	defer srv.Close()
	c := NewClient(Config{URL: srv.URL, AuthToken: "tok"})
	if _, err := c.Execute(context.Background(), []Statement{{SQL: "SELECT 1"}}); err == nil || !strings.Contains(err.Error(), "boom") {
		t.Fatalf("remote error = %v", err)
	}
	httpSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "bad \x1b[31mred", http.StatusUnauthorized)
	}))
	defer httpSrv.Close()
	c2 := NewClient(Config{URL: httpSrv.URL, AuthToken: "tok"})
	_, err := c2.Execute(context.Background(), []Statement{{SQL: "SELECT 1"}})
	if err == nil || !strings.Contains(err.Error(), "401") {
		t.Fatalf("http error = %v", err)
	}
	if strings.ContainsAny(err.Error(), "\x1b") {
		t.Fatalf("error contains escape char: %q", err.Error())
	}
}

func TestReadKDFInitialized(t *testing.T) {
	salt := "00112233445566778899aabbccddeeff"
	srv := newSaltServer(t, []string{
		`{"results":[{"type":"ok","response":{"type":"execute","result":{"cols":[{"name":"key"},{"name":"value"}],"rows":[[{"type":"text","value":"kdf_salt"},{"type":"text","value":"` + salt + `"}],[{"type":"text","value":"kdf_params"},{"type":"text","value":"{\"version\":1}"}]]}}},{"type":"ok","response":{"type":"close"}}]}`,
	})
	c := NewClient(Config{URL: srv.URL, AuthToken: "tok"})
	got, params, ok, err := c.ReadKDF(context.Background())
	if err != nil || !ok || len(got) != 16 || params != `{"version":1}` {
		t.Fatalf("salt=%x params=%q ok=%v err=%v", got, params, ok, err)
	}
}

func TestReadKDFUninitialized(t *testing.T) {
	srv := newSaltServer(t, []string{
		`{"results":[{"type":"ok","response":{"type":"execute","result":{"cols":[],"rows":[]}}},{"type":"ok","response":{"type":"close"}}]}`,
		`{"results":[{"type":"ok","response":{"type":"execute","result":{"cols":[{"name":"n"}],"rows":[[{"type":"integer","value":"0"}]]}}},{"type":"ok","response":{"type":"close"}}]}`,
	})
	c := NewClient(Config{URL: srv.URL, AuthToken: "tok"})
	if _, _, ok, err := c.ReadKDF(context.Background()); err != nil || ok {
		t.Fatalf("ok=%v err=%v", ok, err)
	}
}

func TestEnsureKDFCreatesWhenEmpty(t *testing.T) {
	var meta = map[string]string{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req wireReq
		_ = json.NewDecoder(r.Body).Decode(&req)
		sql := req.Requests[0].Stmt.SQL
		switch {
		case strings.HasPrefix(sql, "SELECT key, value"):
			rows := [][]any{}
			for _, k := range []string{"kdf_salt", "kdf_params"} {
				if v, ok := meta[k]; ok {
					rows = append(rows, []any{k, v})
				}
			}
			w.Write(okResponse([]string{"key", "value"}, rows))
		case strings.HasPrefix(sql, "SELECT COUNT"):
			w.Write(okResponse([]string{"n"}, [][]any{{int64(len(meta) / 2)}}))
		case strings.HasPrefix(sql, "INSERT OR IGNORE"):
			args := req.Requests[0].Stmt.Args
			meta["kdf_salt"] = args[0].Value.(string)
			meta["kdf_params"] = args[1].Value.(string)
			w.Write(okResponse(nil, nil))
		default:
			t.Errorf("unexpected SQL %q", sql)
		}
	}))
	defer srv.Close()
	c := NewClient(Config{URL: srv.URL, AuthToken: "tok"})
	params := `{"version":1}`
	salt, gotParams, err := c.EnsureKDF(context.Background(), params)
	if err != nil || len(salt) != 16 || gotParams != params {
		t.Fatalf("salt=%x params=%q err=%v", salt, gotParams, err)
	}
}

func TestEnsureKDFRefusesRowsWithoutSalt(t *testing.T) {
	srv := newSaltServer(t, []string{
		`{"results":[{"type":"ok","response":{"type":"execute","result":{"cols":[],"rows":[]}}},{"type":"ok","response":{"type":"close"}}]}`,
		`{"results":[{"type":"ok","response":{"type":"execute","result":{"cols":[{"name":"n"}],"rows":[[{"type":"integer","value":"2"}]]}}},{"type":"ok","response":{"type":"close"}}]}`,
	})
	c := NewClient(Config{URL: srv.URL, AuthToken: "tok"})
	if _, _, err := c.EnsureKDF(context.Background(), "{}"); err == nil || !strings.Contains(err.Error(), "no kdf_salt") {
		t.Fatalf("err = %v", err)
	}
}

func TestFetchAndUpsertRows(t *testing.T) {
	var upsertSQL string
	var upsertArgs []any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req wireReq
		_ = json.NewDecoder(r.Body).Decode(&req)
		if strings.HasPrefix(req.Requests[0].Stmt.SQL, "SELECT id") {
			w.Write(okResponse([]string{"id", "payload", "updated_at", "device_id", "deleted"},
				[][]any{{"row1", "envbind1:abc", int64(100), "dev1", int64(0)}, {"row2", "envbind1:def", int64(200), "dev2", int64(1)}}))
			return
		}
		upsertSQL = req.Requests[0].Stmt.SQL
		for _, a := range req.Requests[0].Stmt.Args {
			upsertArgs = append(upsertArgs, a.Value)
		}
		w.Write(okResponse(nil, nil))
	}))
	defer srv.Close()
	c := NewClient(Config{URL: srv.URL, AuthToken: "tok"})
	rows, err := c.FetchRows(context.Background())
	if err != nil || len(rows) != 2 || rows[0].ID != "row1" || rows[0].UpdatedAt != 100 || rows[1].Deleted != true {
		t.Fatalf("rows=%+v err=%v", rows, err)
	}
	err = c.UpsertRows(context.Background(), []Row{{ID: "r", Payload: "p", UpdatedAt: 5, DeviceID: "d", Deleted: true}})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(upsertSQL, "INSERT INTO envbind_rows") || !strings.Contains(upsertSQL, "ON CONFLICT(id) DO UPDATE") {
		t.Fatalf("sql = %q", upsertSQL)
	}
	if len(upsertArgs) != 5 || upsertArgs[0] != "r" || upsertArgs[4] != "1" {
		t.Fatalf("args = %#v", upsertArgs)
	}
}

func newSaltServer(t *testing.T, responses []string) *httptest.Server {
	t.Helper()
	i := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if i >= len(responses) {
			t.Errorf("unexpected extra request")
			return
		}
		w.Write([]byte(responses[i]))
		i++
	}))
	t.Cleanup(srv.Close)
	return srv
}
