package sync

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"time"

	"github.com/fazaimron27/envbind/internal/binding"
	"github.com/fazaimron27/envbind/internal/store"
	"github.com/fazaimron27/envbind/internal/turso"
)

// Remote is the Turso surface sync needs. Tests inject an in-memory fake.
type Remote interface {
	EnsureSchema(ctx context.Context) error
	// EnsureKDF returns the remote KDF salt and parameters, creating them from
	// defaultParams when the remote is empty.
	EnsureKDF(ctx context.Context, defaultParams string) (salt []byte, paramsJSON string, err error)
	// ReadKDF is read-only and reports initialized=false when the remote has no
	// KDF metadata yet.
	ReadKDF(ctx context.Context) (salt []byte, paramsJSON string, initialized bool, err error)
	FetchRows(ctx context.Context) ([]turso.Row, error)
	UpsertRows(ctx context.Context, rows []turso.Row) error
	DeleteRows(ctx context.Context, ids []string) error
	PurgeTombstones(ctx context.Context) (int64, error)
	ReadManifest(ctx context.Context) (raw string, exists bool, err error)
	WriteManifest(ctx context.Context, raw string) error
	// Commit applies row upserts, deletions, tombstone purge, and the manifest
	// write atomically.
	Commit(ctx context.Context, rows []turso.Row, deleteIDs []string, purgeTombstones bool, manifestRaw string, expectedVersion int64) error
}

// Options configures one sync run.
type Options struct {
	Store        store.Store
	Remote       Remote
	Passphrase   string
	DeviceID     string
	StatePath    string
	PreferLocal  bool
	PreferRemote bool
	DryRun       bool
	Now          func() time.Time
}

// Result summarizes a sync run.
type Result struct {
	LocalRows         int
	RemoteRows        int
	Pushed            int
	Pulled            int
	Unchanged         int
	Conflicts         []string
	RemoteInitialized bool
}

type record struct {
	Binding string `json:"binding"`
	Key     string `json:"key"`
	Value   string `json:"value"`
	Deleted bool   `json:"deleted"`
}

type rowInfo struct {
	binding string
	key     string
	value   string
	hash    string
}

type pushOp struct {
	info    rowInfo // binding/key; value empty for tombstones
	deleted bool
}

type pullOp struct {
	binding string
	key     string
	value   string
	del     bool
}

// Run performs a bidirectional sync. With DryRun it only computes the plan and
// returns counts/conflicts without writing remotely, locally, or to state.
func Run(ctx context.Context, opts Options) (Result, error) {
	var res Result
	if opts.Store == nil || opts.Remote == nil {
		return res, errors.New("sync: store and remote are required")
	}
	if opts.Passphrase == "" {
		return res, errors.New("sync: passphrase is empty (set ENVBIND_SYNC_KEY)")
	}
	if len([]rune(opts.Passphrase)) < 12 {
		return res, errors.New("sync: passphrase must be at least 12 characters")
	}
	if opts.PreferLocal && opts.PreferRemote {
		return res, errors.New("sync: --prefer-local and --prefer-remote are mutually exclusive")
	}
	if opts.StatePath == "" {
		return res, errors.New("sync: state path is required")
	}
	now := opts.Now
	if now == nil {
		now = time.Now
	}
	var keys Keys
	var salt []byte
	var params KDFParams
	var paramsJSON string
	var initialized bool
	var err error
	if opts.DryRun {
		salt, paramsJSON, initialized, err = opts.Remote.ReadKDF(ctx)
		if err != nil {
			return res, err
		}
		res.RemoteInitialized = initialized
		if !initialized {
			n, err := countLocalRows(ctx, opts.Store)
			if err != nil {
				return res, err
			}
			res.LocalRows = n
			res.Pushed = n
			return res, nil
		}
		params, err = ParseKDFParams(paramsJSON)
		if err != nil {
			return res, err
		}
		keys, err = DeriveKeysWith(opts.Passphrase, salt, params)
		if err != nil {
			return res, err
		}
	} else {
		if err := opts.Remote.EnsureSchema(ctx); err != nil {
			return res, err
		}
		salt, paramsJSON, err = opts.Remote.EnsureKDF(ctx, DefaultKDFJSON())
		if err != nil {
			return res, err
		}
		res.RemoteInitialized = true
		params, err = ParseKDFParams(paramsJSON)
		if err != nil {
			return res, err
		}
		keys, err = DeriveKeysWith(opts.Passphrase, salt, params)
		if err != nil {
			return res, err
		}
	}

	kdfDigest := keys.KDFDigest(salt, params)
	st, err := loadState(opts.StatePath, keys)
	if err != nil {
		return res, fmt.Errorf("load sync state: %w", err)
	}

	local, err := loadLocal(ctx, opts.Store, keys)
	if err != nil {
		return res, err
	}
	res.LocalRows = len(local)

	remoteRows, err := opts.Remote.FetchRows(ctx)
	if err != nil {
		return res, err
	}
	mf, err := verifyManifest(ctx, opts.Remote, keys, remoteRows, st.Version, len(st.Rows) > 0, kdfDigest)
	if err != nil {
		return res, err
	}
	remote := map[string]rowInfo{}
	remoteNames := map[string]rowInfo{}
	for _, rr := range remoteRows {
		info, err := decryptRow(keys, rr)
		if err != nil {
			return res, fmt.Errorf("remote row %s: %w", rr.ID, err)
		}
		if rr.Deleted {
			remoteNames[rr.ID] = info
			continue
		}
		remote[rr.ID] = info
		res.RemoteRows++
	}

	next := syncState{Rows: map[string]stateRow{}, Version: max(st.Version, mf.Version)}

	ids := map[string]bool{}
	for id := range local {
		ids[id] = true
	}
	for id := range remote {
		ids[id] = true
	}
	for id := range st.Rows {
		ids[id] = true
	}
	for id := range remoteNames {
		ids[id] = true
	}
	sorted := make([]string, 0, len(ids))
	for id := range ids {
		sorted = append(sorted, id)
	}
	sort.Strings(sorted)

	var pushes []pushOp
	var pulls []pullOp
	for _, id := range sorted {
		l, lOK := local[id]
		r, rOK := remote[id]
		b, bOK := st.Rows[id]
		localState, remoteState, baseState := "", "", ""
		if lOK {
			localState = l.hash
		}
		if rOK {
			remoteState = r.hash
		}
		if bOK {
			baseState = b.Hash
		}
		changedL := localState != baseState
		changedR := remoteState != baseState
		label := conflictLabel(id, l, lOK, r, rOK, remoteNames, b, bOK)

		setState := func(info rowInfo) {
			next.Rows[id] = stateRow{Hash: info.hash, Binding: info.binding, Key: info.key}
		}
		queuePush := func() error {
			if lOK {
				pushes = append(pushes, pushOp{info: l})
				setState(l)
				return nil
			}
			names := baseNames(b, bOK, remoteNames[id])
			if names.binding == "" || names.key == "" {
				return fmt.Errorf("sync: cannot locate names for deleted row %s", id)
			}
			pushes = append(pushes, pushOp{info: rowInfo{binding: names.binding, key: names.key}, deleted: true})
			return nil
		}
		queuePull := func() error {
			if rOK {
				pulls = append(pulls, pullOp{binding: r.binding, key: r.key, value: r.value})
				setState(r)
				return nil
			}
			names := baseNames(b, bOK, remoteNames[id])
			if names.binding == "" || names.key == "" {
				if lOK {
					names = rowInfo{binding: l.binding, key: l.key}
				} else {
					return fmt.Errorf("sync: cannot locate names for remote deletion %s", id)
				}
			}
			pulls = append(pulls, pullOp{binding: names.binding, key: names.key, del: true})
			return nil
		}

		switch {
		case !changedL && !changedR:
			res.Unchanged++
			if lOK {
				setState(l)
			}
		case changedL && !changedR:
			if err := queuePush(); err != nil {
				return res, err
			}
			res.Pushed++
		case !changedL && changedR:
			if err := queuePull(); err != nil {
				return res, err
			}
			res.Pulled++
		default: // both changed
			if localState == remoteState {
				res.Unchanged++
				if lOK {
					setState(l)
				}
				continue
			}
			res.Conflicts = append(res.Conflicts, label)
			switch {
			case opts.PreferLocal:
				if err := queuePush(); err != nil {
					return res, err
				}
				res.Pushed++
			case opts.PreferRemote:
				if err := queuePull(); err != nil {
					return res, err
				}
				res.Pulled++
			default:
				// Keep previous base so the conflict is detected again next run.
				if bOK {
					next.Rows[id] = b
				}
			}
		}
	}

	if opts.DryRun {
		return res, nil
	}

	// Push remote changes first.
	if len(pushes) > 0 {
		rows := make([]turso.Row, 0, len(pushes))
		ms := now().UnixMilli()
		for _, p := range pushes {
			id := keys.RowID(p.info.binding, p.info.key)
			value := p.info.value
			if p.deleted {
				value = ""
			}
			payload, err := json.Marshal(record{Binding: p.info.binding, Key: p.info.key, Value: value, Deleted: p.deleted})
			if err != nil {
				return res, err
			}
			aad := RowAAD(id, p.deleted, ms, opts.DeviceID)
			env, err := keys.EncryptPayload(aad, payload)
			if err != nil {
				return res, err
			}
			rows = append(rows, turso.Row{
				ID:        id,
				Payload:   env,
				UpdatedAt: ms,
				DeviceID:  opts.DeviceID,
				Deleted:   p.deleted,
			})
		}
		finalByID := map[string]turso.Row{}
		for _, r := range remoteRows {
			finalByID[r.ID] = r
		}
		for _, r := range rows {
			finalByID[r.ID] = r
		}
		finalRows := make([]turso.Row, 0, len(finalByID))
		for _, r := range finalByID {
			finalRows = append(finalRows, r)
		}
		version := next.Version + 1
		_, raw, err := buildManifest(keys, finalRows, version, now().UnixMilli(), kdfDigest)
		if err != nil {
			return res, err
		}
		if err := opts.Remote.Commit(ctx, rows, nil, false, raw, mf.Version); err != nil {
			return res, fmt.Errorf("commit remote: %w", err)
		}
		next.Version = version
	}

	// Apply pulled changes locally, grouped by binding.
	if err := applyPulls(ctx, opts.Store, pulls); err != nil {
		return res, err
	}

	if err := saveState(opts.StatePath, next, keys); err != nil {
		return res, fmt.Errorf("save sync state: %w", err)
	}
	return res, nil
}

func baseNames(b stateRow, bOK bool, tomb rowInfo) rowInfo {
	if bOK && b.Binding != "" && b.Key != "" {
		return rowInfo{binding: b.Binding, key: b.Key}
	}
	if tomb.binding != "" && tomb.key != "" {
		return rowInfo{binding: tomb.binding, key: tomb.key}
	}
	return rowInfo{}
}

func conflictLabel(id string, l rowInfo, lOK bool, r rowInfo, rOK bool, tombs map[string]rowInfo, b stateRow, bOK bool) string {
	switch {
	case lOK:
		return l.binding + "/" + l.key
	case rOK:
		return r.binding + "/" + r.key
	case bOK && b.Binding != "":
		return b.Binding + "/" + b.Key
	case tombs[id].binding != "":
		return tombs[id].binding + "/" + tombs[id].key
	default:
		return id
	}
}

func decryptRow(keys Keys, rr turso.Row) (rowInfo, error) {
	aad := RowAAD(rr.ID, rr.Deleted, rr.UpdatedAt, rr.DeviceID)
	plain, err := keys.DecryptPayload(aad, rr.Payload)
	if err != nil {
		return rowInfo{}, err
	}
	var rec record
	if err := json.Unmarshal(plain, &rec); err != nil {
		return rowInfo{}, fmt.Errorf("decode record: %w", err)
	}
	if rec.Deleted != rr.Deleted {
		return rowInfo{}, errors.New("row metadata mismatch: deleted flag")
	}
	if rr.Deleted && rec.Value != "" {
		return rowInfo{}, errors.New("invalid tombstone record")
	}
	if err := binding.Validate(binding.Binding{Name: rec.Binding, Keys: map[string]string{rec.Key: rec.Value}}); err != nil {
		return rowInfo{}, fmt.Errorf("invalid record: %w", err)
	}
	if want := keys.RowID(rec.Binding, rec.Key); want != rr.ID {
		return rowInfo{}, errors.New("row id does not match payload")
	}
	hash := ""
	if !rr.Deleted {
		hash = keys.ValueHash(rec.Value)
	}
	return rowInfo{binding: rec.Binding, key: rec.Key, value: rec.Value, hash: hash}, nil
}

func countLocalRows(ctx context.Context, s store.Store) (int, error) {
	names, err := s.List(ctx)
	if err != nil {
		return 0, err
	}
	n := 0
	for _, name := range names {
		b, err := s.Load(ctx, name)
		if err != nil {
			return 0, err
		}
		n += len(b.Keys)
	}
	return n, nil
}

func loadLocal(ctx context.Context, s store.Store, keys Keys) (map[string]rowInfo, error) {
	names, err := s.List(ctx)
	if err != nil {
		return nil, err
	}
	out := map[string]rowInfo{}
	for _, name := range names {
		b, err := s.Load(ctx, name)
		if err != nil {
			return nil, fmt.Errorf("load local binding %q: %w", name, err)
		}
		for k, v := range b.Keys {
			out[keys.RowID(name, k)] = rowInfo{binding: name, key: k, value: v, hash: keys.ValueHash(v)}
		}
	}
	return out, nil
}

func applyPulls(ctx context.Context, s store.Store, pulls []pullOp) error {
	type ops struct {
		sets map[string]string
		dels []string
	}
	byBinding := map[string]*ops{}
	for _, p := range pulls {
		o := byBinding[p.binding]
		if o == nil {
			o = &ops{sets: map[string]string{}}
			byBinding[p.binding] = o
		}
		if p.del {
			o.dels = append(o.dels, p.key)
		} else {
			o.sets[p.key] = p.value
		}
	}
	names := make([]string, 0, len(byBinding))
	for n := range byBinding {
		names = append(names, n)
	}
	sort.Strings(names)
	for _, name := range names {
		o := byBinding[name]
		if _, err := s.Load(ctx, name); err != nil {
			if errors.Is(err, store.ErrNotFound) && len(o.sets) == 0 {
				continue
			}
			if !errors.Is(err, store.ErrNotFound) {
				return err
			}
		}
		if err := s.Update(ctx, name, func(b *binding.Binding, _ bool) error {
			if b.Keys == nil {
				b.Keys = map[string]string{}
			}
			for k, v := range o.sets {
				b.Keys[k] = v
			}
			for _, k := range o.dels {
				delete(b.Keys, k)
			}
			return nil
		}); err != nil {
			return err
		}
		// Drop bindings that became empty after remote deletions.
		if b, err := s.Load(ctx, name); err == nil && len(b.Keys) == 0 {
			if err := s.Delete(ctx, name); err != nil {
				return err
			}
		}
	}
	return nil
}
