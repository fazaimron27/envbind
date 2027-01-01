package store

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/fazaimron27/envbind/internal/binding"
	"github.com/zalando/go-keyring"
)

type fakeClient struct {
	mu      sync.Mutex
	data    map[string]string
	failGet func(user string) error
	failSet func(user, secret string) error
	failDel func(user string) error
}

func newFakeClient() *fakeClient { return &fakeClient{data: map[string]string{}} }

func (f *fakeClient) k(service, user string) string { return service + "|" + user }

func (f *fakeClient) Get(service, user string) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.failGet != nil {
		if err := f.failGet(user); err != nil {
			return "", err
		}
	}
	v, ok := f.data[f.k(service, user)]
	if !ok {
		return "", keyring.ErrNotFound
	}
	return v, nil
}

func (f *fakeClient) Set(service, user, secret string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.failSet != nil {
		if err := f.failSet(user, secret); err != nil {
			return err
		}
	}
	f.data[f.k(service, user)] = secret
	return nil
}

func (f *fakeClient) Delete(service, user string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.failDel != nil {
		if err := f.failDel(user); err != nil {
			return err
		}
	}
	key := f.k(service, user)
	if _, ok := f.data[key]; !ok {
		return keyring.ErrNotFound
	}
	delete(f.data, key)
	return nil
}

func TestKeyringSaveRestoresExistingOnIndexReadFailure(t *testing.T) {
	ctx := context.Background()
	f := newFakeClient()
	k := newKeyringWithClient("svc", f)
	if err := k.Save(ctx, binding.Binding{Name: "dev", Keys: map[string]string{"A": "1"}}); err != nil {
		t.Fatal(err)
	}
	boom := errors.New("read index failed")
	f.failGet = func(user string) error {
		if user == keyIndex {
			return boom
		}
		return nil
	}
	if err := k.Save(ctx, binding.Binding{Name: "dev", Keys: map[string]string{"A": "2"}}); !errors.Is(err, boom) {
		t.Fatalf("save err = %v, want boom", err)
	}
	f.failGet = nil
	got, err := k.Load(ctx, "dev")
	if err != nil {
		t.Fatal(err)
	}
	if got.Keys["A"] != "1" {
		t.Fatalf("existing binding not restored: %+v", got)
	}
}

func TestKeyringSaveRollsBackNewBindingOnIndexFailure(t *testing.T) {
	ctx := context.Background()
	f := newFakeClient()
	k := newKeyringWithClient("svc", f)
	boom := errors.New("index down")
	f.failGet = func(user string) error {
		if user == keyIndex {
			return boom
		}
		return nil
	}
	if err := k.Save(ctx, binding.Binding{Name: "dev", Keys: map[string]string{"A": "1"}}); !errors.Is(err, boom) {
		t.Fatalf("save err = %v, want boom", err)
	}
	f.failGet = nil
	if _, err := k.Load(ctx, "dev"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("new binding not rolled back: %v", err)
	}
}

func TestKeyringSaveRollsBackOnIndexWriteFailure(t *testing.T) {
	ctx := context.Background()
	f := newFakeClient()
	k := newKeyringWithClient("svc", f)
	boom := errors.New("index write failed")
	f.failSet = func(user, _ string) error {
		if user == keyIndex {
			return boom
		}
		return nil
	}
	if err := k.Save(ctx, binding.Binding{Name: "dev", Keys: map[string]string{"A": "1"}}); !errors.Is(err, boom) {
		t.Fatalf("save err = %v, want boom", err)
	}
	f.failSet = nil
	if _, err := k.Load(ctx, "dev"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("new binding not rolled back: %v", err)
	}
}

func TestKeyringDeleteRestoresIndexOnDeleteFailure(t *testing.T) {
	ctx := context.Background()
	f := newFakeClient()
	k := newKeyringWithClient("svc", f)
	if err := k.Save(ctx, binding.Binding{Name: "dev", Keys: map[string]string{"A": "1"}}); err != nil {
		t.Fatal(err)
	}
	boom := errors.New("delete failed")
	f.failDel = func(user string) error {
		if user == keyBindingPrefix+"dev" {
			return boom
		}
		return nil
	}
	if err := k.Delete(ctx, "dev"); !errors.Is(err, boom) {
		t.Fatalf("delete err = %v, want boom", err)
	}
	f.failDel = nil
	names, err := k.List(ctx)
	if err != nil || len(names) != 1 || names[0] != "dev" {
		t.Fatalf("index not restored: %v, %v", names, err)
	}
	if _, err := k.Load(ctx, "dev"); err != nil {
		t.Fatalf("binding gone: %v", err)
	}
}

func TestKeyringLoadRejectsInvalidStoredBinding(t *testing.T) {
	f := newFakeClient()
	f.data["svc|"+keyBindingPrefix+"dev"] = `{"name":"dev","keys":{"bad-key":"x"}}`
	k := newKeyringWithClient("svc", f)
	if _, err := k.Load(context.Background(), "dev"); err == nil {
		t.Fatal("want error for invalid stored key")
	}
	f.data["svc|"+keyBindingPrefix+"dev"] = `{"name":"other","keys":{}}`
	if _, err := k.Load(context.Background(), "dev"); err == nil {
		t.Fatal("want error for mismatched stored name")
	}
}

func TestKeyringHonorsCanceledContext(t *testing.T) {
	f := newFakeClient()
	k := newKeyringWithClient("svc", f)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := k.List(ctx); !errors.Is(err, context.Canceled) {
		t.Fatalf("List err = %v", err)
	}
	if _, err := k.Load(ctx, "dev"); !errors.Is(err, context.Canceled) {
		t.Fatalf("Load err = %v", err)
	}
	if err := k.Save(ctx, binding.Binding{Name: "dev"}); !errors.Is(err, context.Canceled) {
		t.Fatalf("Save err = %v", err)
	}
	if err := k.Delete(ctx, "dev"); !errors.Is(err, context.Canceled) {
		t.Fatalf("Delete err = %v", err)
	}
}

func TestKeyringSaveConcurrentWithLock(t *testing.T) {
	ctx := context.Background()
	f := newFakeClient()
	lock := t.TempDir() + "/vault.lock"
	k := newKeyringWithLock("svc", f, lock)
	var wg sync.WaitGroup
	errs := make(chan error, 2)
	for _, name := range []string{"alpha", "beta"} {
		wg.Add(1)
		go func(n string) {
			defer wg.Done()
			errs <- k.Save(ctx, binding.Binding{Name: n, Keys: map[string]string{"K": n}})
		}(name)
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
	names, err := k.List(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(names) != 2 || names[0] != "alpha" || names[1] != "beta" {
		t.Fatalf("names = %v, want [alpha beta]", names)
	}
}

func TestKeyringDeleteWorksOnInvalidAndUnlistedBinding(t *testing.T) {
	ctx := context.Background()
	f := newFakeClient()
	f.data["svc|"+keyBindingPrefix+"bad"] = `{"name":"bad","keys":{"bad-key":"x"}}`
	f.data["svc|"+keyIndex] = `["bad"]`
	k := newKeyringWithClient("svc", f)
	if err := k.Delete(ctx, "bad"); err != nil {
		t.Fatalf("delete invalid binding: %v", err)
	}
	if _, ok := f.data["svc|"+keyBindingPrefix+"bad"]; ok {
		t.Fatal("binding not deleted")
	}

	f.data["svc|"+keyBindingPrefix+"ghost"] = `{"name":"ghost","keys":{}}`
	if err := k.Delete(ctx, "ghost"); err != nil {
		t.Fatalf("delete unlisted binding: %v", err)
	}
}

func TestKeyringListFiltersInvalidNames(t *testing.T) {
	f := newFakeClient()
	f.data["svc|"+keyIndex] = `["dev","bad\u001b[31mname","dev","other"]`
	k := newKeyringWithClient("svc", f)
	names, err := k.List(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(names) != 2 || names[0] != "dev" || names[1] != "other" {
		t.Fatalf("names = %q", names)
	}
}

func TestLockPathResistsTraversal(t *testing.T) {
	p := lockPathFor("../../etc/passwd")
	if strings.Contains(p, "..") {
		t.Fatalf("lock path escapes: %q", p)
	}
	if filepath.Base(p) == p || !strings.HasSuffix(p, ".lock") {
		t.Fatalf("unexpected lock path: %q", p)
	}
	q := lockPathFor("other.service")
	if q == p {
		t.Fatal("different services share a lock file")
	}
}

func TestLockWaitHonorsContext(t *testing.T) {
	path := filepath.Join(t.TempDir(), "x.lock")
	holding := make(chan struct{})
	release := make(chan struct{})
	done := make(chan error, 1)
	go func() {
		done <- lockFile(context.Background(), path, false, func() error {
			close(holding)
			<-release
			return nil
		})
	}()
	<-holding
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	err := lockFile(ctx, path, false, func() error { return nil })
	close(release)
	<-done
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("err = %v, want deadline exceeded", err)
	}
}

func TestKeyringUpdateMergesConcurrentChanges(t *testing.T) {
	ctx := context.Background()
	f := newFakeClient()
	k := newKeyringWithLock("svc", f, filepath.Join(t.TempDir(), "v.lock"))
	if err := k.Save(ctx, binding.Binding{Name: "dev", Keys: map[string]string{"BASE": "0"}}); err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	errs := make(chan error, 2)
	for _, kv := range [][2]string{{"A", "1"}, {"B", "2"}} {
		wg.Add(1)
		go func(kv [2]string) {
			defer wg.Done()
			errs <- k.Update(ctx, "dev", func(b *binding.Binding, existed bool) error {
				if !existed {
					t.Error("expected existing binding")
				}
				b.Keys[kv[0]] = kv[1]
				return nil
			})
		}(kv)
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
	got, err := k.Load(ctx, "dev")
	if err != nil {
		t.Fatal(err)
	}
	if got.Keys["BASE"] != "0" || got.Keys["A"] != "1" || got.Keys["B"] != "2" {
		t.Fatalf("lost update: %+v", got.Keys)
	}
}

func TestKeyringDeleteCleansDanglingIndexEntry(t *testing.T) {
	ctx := context.Background()
	f := newFakeClient()
	f.data["svc|"+keyIndex] = `["staging"]`
	k := newKeyringWithClient("svc", f)
	if err := k.Delete(ctx, "staging"); err != nil {
		t.Fatalf("delete dangling entry: %v", err)
	}
	names, err := k.List(ctx)
	if err != nil || len(names) != 0 {
		t.Fatalf("index not cleaned: %v, %v", names, err)
	}
	if err := k.Delete(ctx, "staging"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("second delete = %v, want ErrNotFound", err)
	}
}
