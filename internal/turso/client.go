package turso

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

const (
	defaultTimeout   = 30 * time.Second
	maxResponseBytes = 16 << 20
	saltKey          = "kdf_salt"
	saltBytes        = 16
)

const (
	createRowsSQL = `CREATE TABLE IF NOT EXISTS envbind_rows (
		id TEXT PRIMARY KEY,
		payload TEXT NOT NULL,
		updated_at INTEGER NOT NULL,
		device_id TEXT NOT NULL,
		deleted INTEGER NOT NULL DEFAULT 0
	)`
	createMetaSQL = `CREATE TABLE IF NOT EXISTS envbind_meta (
		key TEXT PRIMARY KEY,
		value TEXT NOT NULL
	)`
)

// Row is one encrypted sync row. Payload is an envelope; Deleted marks a
// tombstone.
type Row struct {
	ID        string
	Payload   string
	UpdatedAt int64
	DeviceID  string
	Deleted   bool
}

// Client is a minimal Turso Hrana HTTP client.
type Client struct {
	Config Config
	HTTP   *http.Client
}

// NewClient returns a client with a 30s timeout and redirects disabled.
func NewClient(cfg Config) *Client {
	return &Client{Config: cfg, HTTP: &http.Client{
		Timeout: defaultTimeout,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}}
}

func (c *Client) httpClient() *http.Client {
	if c.HTTP != nil {
		return c.HTTP
	}
	return &http.Client{Timeout: defaultTimeout}
}

// Execute runs the statements in one pipeline request and returns decoded
// execute results.
func (c *Client) Execute(ctx context.Context, stmts []Statement) ([]Result, error) {
	body, err := buildRequests(stmts)
	if err != nil {
		return nil, err
	}
	data, err := c.postPipeline(ctx, body)
	if err != nil {
		return nil, err
	}
	results, err := decodeResults(data)
	if err != nil {
		return nil, err
	}
	if len(results) != len(stmts) {
		return nil, fmt.Errorf("turso: unexpected result count %d, want %d", len(results), len(stmts))
	}
	return results, nil
}

func (c *Client) postPipeline(ctx context.Context, body requestBody) ([]byte, error) {
	encoded, err := marshalNoEscape(body)
	if err != nil {
		return nil, err
	}
	endpoint := strings.TrimRight(c.Config.URL, "/") + "/v2/pipeline"
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(encoded))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+c.Config.AuthToken)
	resp, err := c.httpClient().Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseBytes+1))
	if err != nil {
		return nil, err
	}
	if len(data) > maxResponseBytes {
		return nil, errors.New("turso: response body too large")
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("turso: HTTP %d: %s", resp.StatusCode, cleanRemoteText(strings.TrimSpace(string(data))))
	}
	return data, nil
}

// Commit applies row upserts, row deletions, optional tombstone purge, and the
// signed manifest write in one transactional Hrana batch.
func (c *Client) Commit(ctx context.Context, rows []Row, deleteIDs []string, purgeTombstones bool, manifestRaw string, expectedVersion int64) error {
	// Optimistic-concurrency guard: fail the whole batch (via integer overflow
	// in the ELSE branch) when the stored manifest version no longer matches.
	guard := Statement{
		SQL:  "SELECT CASE WHEN COALESCE(json_extract((SELECT value FROM envbind_meta WHERE key = ?), '$.version'), 0) = ? THEN 1 ELSE abs(-9223372036854775808) END",
		Args: []any{manifestKey, expectedVersion},
	}
	stmts := []Statement{guard}
	if len(rows) > 0 {
		sql, args := upsertRowsStatement(rows)
		stmts = append(stmts, Statement{SQL: sql, Args: args})
	}
	if len(deleteIDs) > 0 {
		placeholders := make([]string, len(deleteIDs))
		args := make([]any, len(deleteIDs))
		for i, id := range deleteIDs {
			placeholders[i] = "?"
			args[i] = id
		}
		stmts = append(stmts, Statement{SQL: "DELETE FROM envbind_rows WHERE id IN (" + strings.Join(placeholders, ", ") + ")", Args: args})
	}
	if purgeTombstones {
		stmts = append(stmts, Statement{SQL: "DELETE FROM envbind_rows WHERE deleted = 1"})
	}
	if manifestRaw != "" {
		stmts = append(stmts, Statement{
			SQL:  "INSERT INTO envbind_meta (key, value) VALUES (?, ?) ON CONFLICT(key) DO UPDATE SET value = excluded.value",
			Args: []any{manifestKey, manifestRaw},
		})
	}
	body, err := buildBatchRequest(stmts)
	if err != nil {
		return err
	}
	data, err := c.postPipeline(ctx, body)
	if err != nil {
		return err
	}
	if err := decodeBatchResult(data); err != nil {
		if strings.Contains(strings.ToLower(err.Error()), "integer overflow") {
			return errors.New("turso: commit conflict: remote changed concurrently; re-run sync")
		}
		return err
	}
	return nil
}

// EnsureSchema creates the envbind tables if they do not exist.
func (c *Client) EnsureSchema(ctx context.Context) error {
	_, err := c.Execute(ctx, []Statement{{SQL: createRowsSQL}, {SQL: createMetaSQL}})
	return err
}

func isNoSuchTable(err error) bool {
	return err != nil && strings.Contains(strings.ToLower(err.Error()), "no such table")
}

func (c *Client) rowCount(ctx context.Context) (int64, error) {
	res, err := c.Execute(ctx, []Statement{{SQL: "SELECT COUNT(*) FROM envbind_rows"}})
	if err != nil {
		if isNoSuchTable(err) {
			return 0, nil
		}
		return 0, err
	}
	if len(res[0].Rows) == 0 {
		return 0, nil
	}
	return rowInt(res[0].Rows, 0, 0), nil
}

// ReadKDF returns the remote KDF salt and parameters without writing anything.
// initialized is false when the remote has no KDF salt yet.
func (c *Client) ReadKDF(ctx context.Context) ([]byte, string, bool, error) {
	res, err := c.Execute(ctx, []Statement{{SQL: "SELECT key, value FROM envbind_meta WHERE key IN ('kdf_salt', 'kdf_params')"}})
	if err != nil {
		if isNoSuchTable(err) {
			return nil, "", false, nil
		}
		return nil, "", false, err
	}
	var saltHex, params string
	for i := range res[0].Rows {
		switch rowString(res[0].Rows, i, 0) {
		case saltKey:
			saltHex = rowString(res[0].Rows, i, 1)
		case "kdf_params":
			params = rowString(res[0].Rows, i, 1)
		}
	}
	if saltHex == "" {
		n, err := c.rowCount(ctx)
		if err != nil {
			return nil, "", false, err
		}
		if n > 0 {
			return nil, "", false, errors.New("turso: remote has rows but no kdf_salt; refusing to create a new key")
		}
		return nil, "", false, nil
	}
	salt, err := parseSalt(saltHex)
	if err != nil {
		return nil, "", false, err
	}
	return salt, params, true, nil
}

// EnsureKDF returns the remote KDF salt and parameters, creating them from
// defaultParams when the remote is empty.
func (c *Client) EnsureKDF(ctx context.Context, defaultParams string) ([]byte, string, error) {
	salt, params, ok, err := c.ReadKDF(ctx)
	if err != nil {
		return nil, "", err
	}
	if ok {
		return salt, params, nil
	}
	saltBytes := make([]byte, saltBytes)
	if _, err := io.ReadFull(rand.Reader, saltBytes); err != nil {
		return nil, "", err
	}
	_, err = c.Execute(ctx, []Statement{{
		SQL:  "INSERT OR IGNORE INTO envbind_meta (key, value) VALUES ('kdf_salt', ?), ('kdf_params', ?)",
		Args: []any{hex.EncodeToString(saltBytes), defaultParams},
	}})
	if err != nil {
		return nil, "", err
	}
	salt, params, ok, err = c.ReadKDF(ctx)
	if err != nil {
		return nil, "", err
	}
	if !ok {
		return nil, "", errors.New("turso: failed to read kdf_salt after insert")
	}
	return salt, params, nil
}

func parseSalt(v any) ([]byte, error) {
	s, ok := v.(string)
	if !ok {
		return nil, errors.New("turso: kdf_salt is not text")
	}
	b, err := hex.DecodeString(s)
	if err != nil || len(b) < 16 || len(b) > 64 {
		return nil, errors.New("turso: invalid kdf_salt")
	}
	return b, nil
}

func rowInt(rows [][]any, row, col int) int64 {
	if row >= len(rows) || col >= len(rows[row]) {
		return 0
	}
	if n, ok := rows[row][col].(int64); ok {
		return n
	}
	return 0
}

func rowString(rows [][]any, row, col int) string {
	if row >= len(rows) || col >= len(rows[row]) {
		return ""
	}
	if s, ok := rows[row][col].(string); ok {
		return s
	}
	return ""
}

// FetchRows returns every sync row including tombstones.
func (c *Client) FetchRows(ctx context.Context) ([]Row, error) {
	res, err := c.Execute(ctx, []Statement{{
		SQL: "SELECT id, payload, updated_at, device_id, deleted FROM envbind_rows ORDER BY id",
	}})
	if err != nil {
		return nil, err
	}
	rows := make([]Row, 0, len(res[0].Rows))
	for i := range res[0].Rows {
		r := Row{
			ID:        rowString(res[0].Rows, i, 0),
			Payload:   rowString(res[0].Rows, i, 1),
			UpdatedAt: rowInt(res[0].Rows, i, 2),
			DeviceID:  rowString(res[0].Rows, i, 3),
			Deleted:   rowInt(res[0].Rows, i, 4) != 0,
		}
		if r.ID == "" {
			return nil, errors.New("turso: row with empty id")
		}
		rows = append(rows, r)
	}
	return rows, nil
}

func upsertRowsStatement(rows []Row) (string, []any) {
	var b strings.Builder
	b.WriteString("INSERT INTO envbind_rows (id, payload, updated_at, device_id, deleted) VALUES ")
	args := make([]any, 0, len(rows)*5)
	for i, r := range rows {
		if i > 0 {
			b.WriteString(", ")
		}
		b.WriteString("(?, ?, ?, ?, ?)")
		args = append(args, r.ID, r.Payload, r.UpdatedAt, r.DeviceID, r.Deleted)
	}
	b.WriteString(" ON CONFLICT(id) DO UPDATE SET payload = excluded.payload, updated_at = excluded.updated_at, device_id = excluded.device_id, deleted = excluded.deleted")
	return b.String(), args
}

// UpsertRows writes all rows in one statement.
func (c *Client) UpsertRows(ctx context.Context, rows []Row) error {
	if len(rows) == 0 {
		return nil
	}
	sql, args := upsertRowsStatement(rows)
	_, err := c.Execute(ctx, []Statement{{SQL: sql, Args: args}})
	return err
}

const manifestKey = "manifest"

// ReadManifest returns the stored signed manifest JSON, or exists=false.
func (c *Client) ReadManifest(ctx context.Context) (string, bool, error) {
	res, err := c.Execute(ctx, []Statement{{SQL: "SELECT value FROM envbind_meta WHERE key = ?", Args: []any{manifestKey}}})
	if err != nil {
		if isNoSuchTable(err) {
			return "", false, nil
		}
		return "", false, err
	}
	if len(res[0].Rows) == 0 {
		return "", false, nil
	}
	return rowString(res[0].Rows, 0, 0), true, nil
}

// WriteManifest stores the signed manifest JSON.
func (c *Client) WriteManifest(ctx context.Context, raw string) error {
	_, err := c.Execute(ctx, []Statement{{
		SQL:  "INSERT INTO envbind_meta (key, value) VALUES (?, ?) ON CONFLICT(key) DO UPDATE SET value = excluded.value",
		Args: []any{manifestKey, raw},
	}})
	return err
}

// DeleteRows deletes rows by id.
func (c *Client) DeleteRows(ctx context.Context, ids []string) error {
	if len(ids) == 0 {
		return nil
	}
	placeholders := make([]string, len(ids))
	args := make([]any, len(ids))
	for i, id := range ids {
		placeholders[i] = "?"
		args[i] = id
	}
	_, err := c.Execute(ctx, []Statement{{
		SQL:  "DELETE FROM envbind_rows WHERE id IN (" + strings.Join(placeholders, ", ") + ")",
		Args: args,
	}})
	return err
}

// PurgeTombstones deletes all rows marked deleted and returns the count.
func (c *Client) PurgeTombstones(ctx context.Context) (int64, error) {
	res, err := c.Execute(ctx, []Statement{{SQL: "DELETE FROM envbind_rows WHERE deleted = 1"}})
	if err != nil {
		return 0, err
	}
	return res[0].Affected, nil
}
